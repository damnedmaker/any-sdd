package engine_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// onBoth runs f on a SQLite engine and, when one is configured, on Postgres.
func onBoth(t *testing.T, f func(t *testing.T, e *engine.Engine)) {
	t.Run("sqlite", func(t *testing.T) {
		e, _ := newEngine(t)
		f(t, e)
	})
	t.Run("postgres", func(t *testing.T) { f(t, newPostgresEngine(t)) })
}

// specsIn creates draft specs ranked in the given order.
func specsIn(t *testing.T, e *engine.Engine, names ...string) map[string]sdd.Ref {
	t.Helper()
	out := map[string]sdd.Ref{}
	for _, n := range names {
		out[n] = must(e.CreateSpec(t.Context(), writer, sdd.SpecInput{Name: n, Title: n})).Ref()
	}
	return out
}

// wantRefusal checks for a conflict that names the dependent and what it needs.
func wantRefusal(t *testing.T, err error, dependent, dep sdd.Ref) {
	t.Helper()
	wantErr(t, err, sdd.ErrConflict)
	if want := dependent.String() + " depends on " + dep.String(); !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to say %q", err, want)
	}
}

// putInStatus walks a draft spec along the lifecycle up to to.
func putInStatus(t *testing.T, e *engine.Engine, name string, to sdd.SpecStatus) {
	t.Helper()
	ctx := t.Context()
	for _, st := range []sdd.SpecStatus{sdd.SpecDraft, sdd.SpecReview, sdd.SpecApproved, sdd.SpecInProgress, sdd.SpecDone} {
		switch st {
		case sdd.SpecDraft:
		case sdd.SpecApproved:
			must(e.Approve(ctx, approver, name, sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
		default:
			must(e.UpdateSpec(ctx, writer, name, status(st)))
		}
		if st == to {
			return
		}
	}
}

func TestMoveSpecKeepsDependencyOrder(t *testing.T) {
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		r := specsIn(t, e, "base", "free", "user", "last")
		must(e.AddEdge(ctx, writer, dependsOn(r["user"], r["base"])))
		_, err := e.MoveSpec(ctx, writer, "user", "base", true)
		wantRefusal(t, err, r["user"], r["base"])
		_, err = e.MoveSpec(ctx, writer, "base", "user", false)
		wantRefusal(t, err, r["user"], r["base"])
		if got := specOrder(t, e); got != "base free user last" {
			t.Fatalf("refused moves left the order %s", got)
		}
		must(e.MoveSpec(ctx, writer, "user", "base", false))
		must(e.MoveSpec(ctx, writer, "last", "base", true)) // unrelated specs move freely
		if got := specOrder(t, e); got != "last base user free" {
			t.Fatalf("order = %s, want last base user free", got)
		}
	})
}

func TestMoveSpecIgnoresOtherAndFinishedStatuses(t *testing.T) {
	for _, st := range []sdd.SpecStatus{sdd.SpecReview, sdd.SpecDone} {
		t.Run(string(st), func(t *testing.T) {
			e, _ := newEngine(t)
			ctx := t.Context()
			r := specsIn(t, e, "base", "user")
			must(e.AddEdge(ctx, writer, dependsOn(r["user"], r["base"])))
			putInStatus(t, e, "base", st)
			if st == sdd.SpecDone {
				putInStatus(t, e, "user", st) // the same status, but a finished dependency
			}
			must(e.MoveSpec(ctx, writer, "user", "base", true))
		})
	}
}

// Two specs that contradict each other come together through a status change;
// the pairs of other specs never stop a move.
func TestMoveSpecFixesAnExistingContradiction(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	r := specsIn(t, e, "user", "base", "other")
	putInStatus(t, e, "user", sdd.SpecReview)
	must(e.AddEdge(ctx, writer, dependsOn(r["user"], r["base"])))
	must(e.UpdateSpec(ctx, writer, "user", status(sdd.SpecDraft)))
	must(e.MoveSpec(ctx, writer, "other", "user", true))
	_, err := e.MoveSpec(ctx, writer, "user", "other", true)
	wantRefusal(t, err, r["user"], r["base"])
	must(e.MoveSpec(ctx, writer, "user", "base", false))
	if got := specOrder(t, e); got != "other base user" {
		t.Fatalf("order = %s, want other base user", got)
	}
}

func TestAddEdgeAgainstTheOrderRefused(t *testing.T) {
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		r := specsIn(t, e, "top", "low")
		edge := dependsOn(r["top"], r["low"])
		_, err := e.AddEdge(ctx, writer, edge)
		wantRefusal(t, err, r["top"], r["low"])
		wantErr(t, e.RemoveEdge(ctx, writer, edge), sdd.ErrNotFound)
		if got := specOrder(t, e); got != "top low" {
			t.Fatalf("order = %s, want it unchanged", got)
		}
		must(e.MoveSpec(ctx, writer, "low", "top", true))
		must(e.AddEdge(ctx, writer, edge))
	})
}

func TestUnfinishedDependencyStopsStartAndDone(t *testing.T) {
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		r := specsIn(t, e, "base", "user")
		putInStatus(t, e, "user", sdd.SpecApproved)
		must(e.AddEdge(ctx, writer, dependsOn(r["user"], r["base"])))
		task := newTask(t, e, "user", "t", 0)
		start := func() error {
			_, err := e.UpdateTask(ctx, writer, task.ID, taskStatus(sdd.TaskInProgress))
			return err
		}
		to := func(st sdd.SpecStatus) error { _, err := e.UpdateSpec(ctx, writer, "user", status(st)); return err }

		wantRefusal(t, to(sdd.SpecInProgress), r["user"], r["base"])
		wantRefusal(t, start(), r["user"], r["base"])
		if got := must(e.GetTask(ctx, writer, task.ID)).Status; got != sdd.TaskTodo {
			t.Fatalf("the refused start left the task %s", got)
		}
		putInStatus(t, e, "base", sdd.SpecDone)
		if err := start(); err != nil {
			t.Fatal(err)
		}
		moveTask(t, e, task.ID, sdd.TaskReview, sdd.TaskDone)
		must(e.UpdateSpec(ctx, writer, "base", status(sdd.SpecInProgress))) // reopened
		wantRefusal(t, to(sdd.SpecDone), r["user"], r["base"])
		must(e.UpdateSpec(ctx, writer, "base", status(sdd.SpecArchived)))
		if err := to(sdd.SpecDone); err != nil {
			t.Fatal(err)
		}
	})
}

func TestConcurrentMoveAndDependencyKeepTheOrder(t *testing.T) {
	e := newPostgresEngine(t)
	ctx := t.Context()
	r := specsIn(t, e, "base", "user")
	edge := dependsOn(r["user"], r["base"])
	for i := range 25 {
		em, ee := race(
			func() error { _, err := e.MoveSpec(ctx, writer, "user", "base", true); return err },
			func() error { _, err := e.AddEdge(ctx, writer, edge); return err })
		if (em == nil) == (ee == nil) {
			t.Fatalf("round %d: move %v and edge %v; exactly one may succeed", i, em, ee)
		}
		if ee == nil {
			must(edge, e.RemoveEdge(ctx, writer, edge))
		} else {
			must(e.MoveSpec(ctx, writer, "user", "base", false))
		}
	}
}

// A start reads the edges while an edge reads the statuses: without a common
// lock both pass and an in_progress spec ends up ranked above the one it needs.
func TestConcurrentStartAndDependencyKeepTheOrder(t *testing.T) {
	routes := map[string]func(t *testing.T, e *engine.Engine, spec string) func() error{
		"update spec": func(t *testing.T, e *engine.Engine, spec string) func() error {
			return func() error {
				_, err := e.UpdateSpec(t.Context(), writer, spec, status(sdd.SpecInProgress))
				return err
			}
		},
		"start task": func(t *testing.T, e *engine.Engine, spec string) func() error {
			task := newTask(t, e, spec, "t", 0)
			return func() error {
				_, err := e.UpdateTask(t.Context(), writer, task.ID, taskStatus(sdd.TaskInProgress))
				return err
			}
		},
	}
	for name, route := range routes {
		t.Run(name, func(t *testing.T) {
			e := newPostgresEngine(t)
			ctx := t.Context()
			for i := range 25 {
				user, base := fmt.Sprintf("user%d", i), fmt.Sprintf("base%d", i)
				r := specsIn(t, e, user, base) // user ranks above base
				putInStatus(t, e, base, sdd.SpecInProgress)
				putInStatus(t, e, user, sdd.SpecApproved)
				start := route(t, e, user)
				es, ee := race(start, func() error {
					_, err := e.AddEdge(ctx, writer, dependsOn(r[user], r[base]))
					return err
				})
				if (es == nil) == (ee == nil) {
					t.Fatalf("round %d: start %v and edge %v; exactly one may succeed", i, es, ee)
				}
			}
		})
	}
}
