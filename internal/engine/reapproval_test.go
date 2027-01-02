package engine_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// running creates spec s, approved and in progress, with a running build task
// and a waiting one.
func running(t *testing.T) (e *engine.Engine, run, wait sdd.Task) {
	t.Helper()
	e, _ = newEngine(t)
	inReview(t, e, "s")
	run = must(e.CreateTask(t.Context(), writer, sdd.TaskInput{Spec: "s", Title: "run"}))
	wait = must(e.CreateTask(t.Context(), writer, sdd.TaskInput{Spec: "s", Title: "wait"}))
	approve(t, e)
	moveTask(t, e, run.ID, sdd.TaskInProgress)
	return e, run, wait
}

func approve(t *testing.T, e *engine.Engine) {
	t.Helper()
	must(e.Approve(t.Context(), approver, "s", sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
}

func TestChangeAfterApprovalSendsTheSpecBack(t *testing.T) {
	implPlan := &sdd.ImplPlan{Goal: "g"}
	research := []string{sdd.LabelResearch}
	title, body, other := "wait", "", "other"
	todo, dropped := sdd.TaskTodo, sdd.TaskDropped
	update := func(p sdd.TaskPatch) func(*testing.T, *engine.Engine, sdd.Task, sdd.Task) {
		return func(t *testing.T, e *engine.Engine, _, wait sdd.Task) {
			must(e.UpdateTask(t.Context(), writer, wait.ID, p))
		}
	}
	create := func(in sdd.TaskInput) func(*testing.T, *engine.Engine, sdd.Task, sdd.Task) {
		in.Spec, in.Title = "s", "new"
		return func(t *testing.T, e *engine.Engine, _, _ sdd.Task) { must(e.CreateTask(t.Context(), writer, in)) }
	}
	putDoc := func(in sdd.DocInput) func(*testing.T, *engine.Engine, sdd.Task, sdd.Task) {
		in.Body = "# Doc\n\ntext"
		return func(t *testing.T, e *engine.Engine, _, _ sdd.Task) { must(e.PutDoc(t.Context(), writer, "s", in)) }
	}
	cases := []struct {
		name   string
		change func(t *testing.T, e *engine.Engine, run, wait sdd.Task)
		want   []string // the changes shown; none: the spec stays in progress
	}{
		{"plan stored", putDoc(sdd.DocInput{Kind: sdd.DocPlan}), []string{"plan version 2, approved version 1"}},
		{"plan published", func(t *testing.T, e *engine.Engine, _, _ sdd.Task) {
			must(e.PublishOutline(t.Context(), writer, "s", sdd.CardKey{Kind: sdd.DocPlan}, nil, ""))
		}, []string{"plan version 2, approved version 1"}},
		{"implementation plan", putDoc(sdd.DocInput{Kind: sdd.DocImplPlan, ImplPlan: implPlan}), []string{"impl_plan version 1, new"}},
		{"build task added", create(sdd.TaskInput{}), []string{"T-3 added: new"}},
		{"build task tree added", func(t *testing.T, e *engine.Engine, _, _ sdd.Task) {
			must(e.CreateTaskTree(t.Context(), writer, "s", 0, []sdd.TaskNode{{Title: "a", Children: []sdd.TaskNode{{Title: "b"}}}}))
		}, []string{"T-3 added: a", "T-4 added: b"}},
		{"build task changed", update(sdd.TaskPatch{Title: &other}), []string{"T-2 changed: other"}},
		{"build task dropped", update(sdd.TaskPatch{Status: &dropped}), []string{"T-2 dropped: wait"}},
		{"build task added and dropped", func(t *testing.T, e *engine.Engine, _, _ sdd.Task) {
			n := must(e.CreateTask(t.Context(), writer, sdd.TaskInput{Spec: "s", Title: "new"}))
			moveTask(t, e, n.ID, sdd.TaskDropped)
		}, []string{"T-3 added and dropped: new"}},
		{"research task made a build task", func(t *testing.T, e *engine.Engine, _, _ sdd.Task) {
			probe := must(e.CreateTask(t.Context(), writer, sdd.TaskInput{Spec: "s", Title: "probe", Labels: research}))
			must(e.UpdateTask(t.Context(), writer, probe.ID, sdd.TaskPatch{Labels: &[]string{}}))
		}, []string{"T-3 added: probe"}},

		{"link added and removed", func(t *testing.T, e *engine.Engine, _, wait sdd.Task) {
			l := must(e.AddLink(t.Context(), writer, wait.Ref().String(), sdd.LinkInput{Kind: sdd.LinkPullRequest, URL: prURL}))
			must(e.AddLink(t.Context(), writer, "s", sdd.LinkInput{Kind: sdd.LinkIssue, URL: prURL}))
			if err := e.RemoveLink(t.Context(), writer, l.ID); err != nil {
				t.Fatal(err)
			}
		}, nil},
		{"task status", func(t *testing.T, e *engine.Engine, run, wait sdd.Task) {
			moveTask(t, e, run.ID, sdd.TaskReview, sdd.TaskDone)
			moveTask(t, e, wait.ID, sdd.TaskInProgress)
		}, nil},
		{"text sent unchanged, assignee and label", update(sdd.TaskPatch{Title: &title, Body: &body, Assignee: &other, Labels: &[]string{"l"}}), nil},
		{"comment", func(t *testing.T, e *engine.Engine, _, wait sdd.Task) {
			must(e.AddComment(t.Context(), writer, wait.Ref().String(), "note"))
		}, nil},
		{"other document", putDoc(sdd.DocInput{Kind: sdd.DocRetro}), nil},
		{"research task", func(t *testing.T, e *engine.Engine, _, _ sdd.Task) {
			b := must(e.CreateTask(t.Context(), writer, sdd.TaskInput{Spec: "s", Title: "b", Labels: research}))
			must(e.UpdateTask(t.Context(), writer, b.ID, sdd.TaskPatch{Body: &other}))
			moveTask(t, e, b.ID, sdd.TaskDropped)
		}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, run, wait := running(t)
			c.change(t, e, run, wait)
			want := sdd.SpecInProgress
			if c.want != nil {
				want = sdd.SpecReview
			}
			if v := must(e.GetSpec(t.Context(), writer, "s")); v.Spec.Status != want || !slices.Equal(v.Changes, c.want) {
				t.Fatalf("status %s, changes %q; want %s, %q", v.Spec.Status, v.Changes, want, c.want)
			}
		})
	}

	t.Run("restored task, and a done spec", func(t *testing.T) {
		e, run, wait := running(t)
		moveTask(t, e, wait.ID, sdd.TaskDropped)
		approve(t, e)
		moveTask(t, e, run.ID, sdd.TaskReview, sdd.TaskDone)
		must(e.UpdateSpec(t.Context(), writer, "s", status(sdd.SpecInProgress)))
		must(e.UpdateSpec(t.Context(), writer, "s", status(sdd.SpecDone)))
		must(e.UpdateTask(t.Context(), writer, wait.ID, sdd.TaskPatch{Status: &todo}))
		if v := must(e.GetSpec(t.Context(), writer, "s")); v.Spec.Status != sdd.SpecReview || !slices.Equal(v.Changes, []string{"T-2 restored: wait"}) {
			t.Fatalf("status %s, changes %q", v.Spec.Status, v.Changes)
		}
	})
}

func TestRunningTasksFinishAndNewOnesWaitForTheNextApproval(t *testing.T) {
	e, run, wait := running(t)
	ctx := t.Context()
	other, start := "other", sdd.TaskInProgress
	// a change cannot be started in the call that makes it
	_, err := e.UpdateTask(ctx, writer, wait.ID, sdd.TaskPatch{Title: &other, Status: &start})
	wantErr(t, err, sdd.ErrConflict)
	_, err = e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: "new", Status: start})
	wantErr(t, err, sdd.ErrConflict)
	if s := must(e.GetSpec(ctx, writer, "s")).Spec.Status; s != sdd.SpecInProgress {
		t.Fatalf("a refused change moved the spec to %s", s)
	}

	must(e.UpdateTask(ctx, writer, wait.ID, sdd.TaskPatch{Title: &other}))
	_, err = e.UpdateTask(ctx, writer, wait.ID, taskStatus(start))
	wantErr(t, err, sdd.ErrConflict)
	moveTask(t, e, run.ID, sdd.TaskReview, sdd.TaskInProgress, sdd.TaskReview, sdd.TaskDone)

	approve(t, e)
	if v := must(e.GetSpec(ctx, writer, "s")); v.Changes != nil {
		t.Fatalf("changes after the approval: %q", v.Changes)
	}
	moveTask(t, e, wait.ID, start)
}

// A person corrects an answer at any time; the spec then goes back to review,
// and the approver sees what changed.
func TestAChangedAnswerSendsTheSpecBack(t *testing.T) {
	// decisions 1 (parent), 2 (its follow-up) and 3 (single), all answered "a"
	answered := func(t *testing.T) (*engine.Engine, string) {
		e, path := newEngine(t)
		inReview(t, e, "s")
		parent := newDecision(t, e, "s", "parent?")
		must(choose(t, e, parent.ID, 0))
		follow := must(addUnder(t, e, "s", parent.ID, 1))
		must(choose(t, e, follow.ID, 0))
		must(choose(t, e, newDecision(t, e, "s", "single?").ID, 0))
		approve(t, e)
		return e, path
	}
	one := 1
	cases := []struct {
		name string
		id   int64
		in   sdd.DecideInput
		want string
	}{
		{"a parent", 1, sdd.DecideInput{Chosen: &one}, `decision 1 changed from "a" to "b"`},
		{"a follow-up", 2, sdd.DecideInput{Chosen: &one}, `decision 2 changed from "x" to "y"`},
		{"a single one, own answer", 3, sdd.DecideInput{Answer: "own"}, `decision 3 changed from "a" to "own"`},
		{"withdraw", 3, sdd.DecideInput{Withdraw: true}, "decision 3 withdrawn"},
		{"replaced_by", 3, sdd.DecideInput{ReplacedBy: 1}, "decision 3 replaced"},
		{"options", 3, sdd.DecideInput{Options: []sdd.OptionEdit{{ID: 1, Text: "a2"}, {ID: 2, Text: "b"}}}, "decision 3 options edited"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := answered(t)
			must(e.Decide(t.Context(), writer, c.id, c.in))
			v := must(e.GetSpec(t.Context(), writer, "s"))
			if v.Spec.Status != sdd.SpecReview || !slices.Equal(v.Changes, []string{c.want}) {
				t.Errorf("status %s, changes %q, want %q", v.Spec.Status, v.Changes, c.want)
			}
		})
	}
	t.Run("replaces on a new decision", func(t *testing.T) {
		e, _ := answered(t)
		must(e.AddDecision(t.Context(), writer, "s", sdd.DecisionInput{Question: "again?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Replaces: 3}))
		v := must(e.GetSpec(t.Context(), writer, "s"))
		if v.Spec.Status != sdd.SpecReview || !slices.Equal(v.Changes, []string{"decision 3 replaced"}) {
			t.Errorf("status %s, changes %q", v.Spec.Status, v.Changes)
		}
	})
	t.Run("what changes no answer", func(t *testing.T) {
		e, _ := answered(t)
		ctx := t.Context()
		late := newDecision(t, e, "s", "late?")
		must(choose(t, e, late.ID, 0))                                                                   // a first answer
		must(choose(t, e, 1, 0))                                                                         // the same option again
		must(e.Decide(ctx, writer, newDecision(t, e, "s", "open?").ID, sdd.DecideInput{Withdraw: true})) // retiring an open one
		agent := who(tenantA, "w", "solo")
		agent.Agent = "kagent/impl"
		_, err := e.Decide(ctx, agent, 1, sdd.DecideInput{Chosen: &one}) // an agent changes no answer
		wantErr(t, err, sdd.ErrConflict)
		_, err = e.Decide(ctx, agent, 1, sdd.DecideInput{Withdraw: true})
		wantErr(t, err, sdd.ErrConflict)
		// the options sent again, with no, the same or a new estimate, or a note
		ten := 10
		resend := func(loc *int, note string) {
			t.Helper()
			must(e.Decide(ctx, writer, 3, sdd.DecideInput{Options: []sdd.OptionEdit{{ID: 1, Text: "a", LOC: loc}, {ID: 2, Text: "b"}}, Note: note}))
		}
		resend(nil, "")
		resend(&ten, "")
		resend(&ten, "")
		resend(nil, "why")
		if s := must(e.GetSpec(ctx, writer, "s")).Spec.Status; s != sdd.SpecApproved {
			t.Errorf("status = %s", s)
		}
		// nor is it listed on a spec that is back in review
		must(choose(t, e, 1, 1))
		resend(nil, "")
		if v := must(e.GetSpec(ctx, writer, "s")); !slices.Equal(v.Changes, []string{`decision 1 changed from "a" to "b"`}) {
			t.Errorf("changes = %q", v.Changes)
		}
	})
	// the change locks the only open question, which must not report the spec ready
	t.Run("no ready event", func(t *testing.T) {
		e, path := answered(t)
		must(addUnder(t, e, "s", 1, 1))
		must(choose(t, e, 1, 1))
		if ops := decisionOps(t, path); strings.Contains(strings.Join(ops, "\n"), `"op":"ready"`) {
			t.Errorf("events = %q", ops)
		}
	})
}

// It holds in every status up to archived, also for a spec already sent back.
func TestAnswersChangeInEveryStatusButArchived(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	d := newDecision(t, e, "s", "q?")
	must(choose(t, e, d.ID, 0))
	now := func() sdd.SpecStatus { return must(e.GetSpec(ctx, writer, "s")).Spec.Status }
	next := 0
	change := func() {
		t.Helper()
		next = 1 - next
		must(choose(t, e, d.ID, next))
	}
	for _, to := range []sdd.SpecStatus{sdd.SpecInProgress, sdd.SpecDone} {
		approve(t, e)
		must(e.UpdateSpec(ctx, writer, "s", status(sdd.SpecInProgress)))
		if to == sdd.SpecDone {
			must(e.UpdateSpec(ctx, writer, "s", status(to)))
		}
		change()
		if now() != sdd.SpecReview {
			t.Fatalf("changed while %s: status %s", to, now())
		}
	}
	change() // in review
	must(e.Approve(ctx, approver, "s", sdd.ApprovalInput{Verdict: sdd.VerdictReject}))
	change() // in draft
	if now() != sdd.SpecDraft {
		t.Fatalf("status = %s", now())
	}
	must(e.UpdateSpec(ctx, writer, "s", status(sdd.SpecArchived)))
	_, err := choose(t, e, d.ID, 1-next)
	wantErr(t, err, sdd.ErrConflict)
}

// A spec changed by an older version stays as it is until the next change.
func TestChangesBeforeTheUpgradeDoNotCount(t *testing.T) {
	e, run, wait := running(t)
	if err := engine.StoreDoc(t.Context(), e, "s", sdd.DocInput{Kind: sdd.DocPlan, Body: "# newer"}); err != nil {
		t.Fatal(err)
	}
	moveTask(t, e, run.ID, sdd.TaskReview, sdd.TaskDone)
	moveTask(t, e, wait.ID, sdd.TaskInProgress)
	if s := must(e.GetSpec(t.Context(), writer, "s")).Spec.Status; s != sdd.SpecInProgress {
		t.Fatalf("status = %s", s)
	}
}

// A question asked during the work is soft: the spec stays approved and only
// the task it belongs to waits.
func TestQuestionAfterApprovalBlocksOnlyItsTask(t *testing.T) {
	cases := []struct {
		name                 string
		onTask, inPlanOfSpec bool
	}{
		{name: "on a task", onTask: true},
		{name: "on the spec"},
		{name: "on the spec, placed in a plan card", inPlanOfSpec: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := newEngine(t)
			ctx := t.Context()
			inReview(t, e, "s")
			asked, other := newTask(t, e, "s", "asked", 0), newTask(t, e, "s", "other", 0)
			approve(t, e)
			ref, in := "s", sdd.DecisionInput{Question: "which?", Options: []string{"x", "y"}, Recommended: -1, Chosen: -1}
			if c.onTask {
				ref = asked.Ref().String()
			}
			if c.inPlanOfSpec {
				in.Card = must(e.Outline(ctx, writer, "s", sdd.CardKey{Kind: sdd.DocPlan}))[0].ID
			}
			must(e.AddDecision(ctx, writer, ref, in))
			if v := must(e.GetSpec(ctx, writer, "s")); v.Spec.Status != sdd.SpecApproved || v.Changes != nil {
				t.Fatalf("status %s, changes %q; want approved, none", v.Spec.Status, v.Changes)
			}
			if got := must(e.GetTask(ctx, writer, asked.ID)).Blocked; got != c.onTask {
				t.Errorf("asked task blocked = %v, want %v", got, c.onTask)
			}
			if must(e.GetTask(ctx, writer, other.ID)).Blocked {
				t.Error("other task is blocked")
			}
			moveTask(t, e, other.ID, sdd.TaskInProgress)
			if !c.onTask {
				moveTask(t, e, asked.ID, sdd.TaskInProgress)
				return
			}
			_, err := e.UpdateTask(ctx, writer, asked.ID, taskStatus(sdd.TaskInProgress))
			wantErr(t, err, sdd.ErrConflict)
			if !strings.Contains(err.Error(), "which?") {
				t.Errorf("err = %v, want the question named", err)
			}
			must(choose(t, e, must(e.GetTask(ctx, writer, asked.ID)).BlockedByDecisions[0], 0))
			moveTask(t, e, asked.ID, sdd.TaskInProgress)
		})
	}
}

// A running task may finish or go back while its question is open, but does not
// start again.
func TestQuestionOnARunningTask(t *testing.T) {
	e, run, wait := running(t)
	ctx := t.Context()
	d := newDecision(t, e, run.Ref().String(), "which?")
	if s := must(e.GetSpec(ctx, writer, "s")).Spec.Status; s != sdd.SpecInProgress {
		t.Fatalf("status = %s", s)
	}
	refused := func() {
		t.Helper()
		_, err := e.UpdateTask(ctx, writer, run.ID, taskStatus(sdd.TaskInProgress))
		wantErr(t, err, sdd.ErrConflict)
	}
	moveTask(t, e, wait.ID, sdd.TaskInProgress)
	moveTask(t, e, run.ID, sdd.TaskTodo)
	refused() // from todo
	must(choose(t, e, d.ID, 0))
	moveTask(t, e, run.ID, sdd.TaskInProgress)
	newDecision(t, e, run.Ref().String(), "and now?")
	moveTask(t, e, run.ID, sdd.TaskReview)
	refused() // from review
	moveTask(t, e, run.ID, sdd.TaskDone)
}
