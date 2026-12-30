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
		{"blocker task", func(t *testing.T, e *engine.Engine, _, _ sdd.Task) {
			b := must(e.CreateTask(t.Context(), writer, sdd.TaskInput{Spec: "s", Title: "b", Kind: sdd.KindBlocker}))
			must(e.UpdateTask(t.Context(), writer, b.ID, sdd.TaskPatch{Body: &other}))
			moveTask(t, e, b.ID, sdd.TaskDropped)
		}, nil},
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

// Going back to review does not unfreeze what was answered before an approval.
func TestAnswersStayFrozenWhenTheSpecIsSentBack(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	d := newDecision(t, e, "s", "q?")
	must(choose(t, e, d.ID, 0))
	approve(t, e)
	task := must(e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: "new"}))
	moveTask(t, e, task.ID, sdd.TaskDropped)

	frozen := func() {
		t.Helper()
		v := must(e.GetSpec(ctx, writer, "s"))
		if !v.AnswersFrozen {
			t.Errorf("answers of a %s spec are not marked frozen", v.Spec.Status)
		}
		_, err := choose(t, e, d.ID, 1)
		wantErr(t, err, sdd.ErrConflict)
		_, err = e.Decide(ctx, writer, d.ID, sdd.DecideInput{Withdraw: true})
		wantErr(t, err, sdd.ErrConflict)
		_, err = e.AddDecision(ctx, writer, "s", sdd.DecisionInput{Question: "again?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Replaces: d.ID})
		wantErr(t, err, sdd.ErrConflict)
	}
	frozen() // in review
	must(e.Approve(ctx, approver, "s", sdd.ApprovalInput{Verdict: sdd.VerdictReject}))
	frozen() // in draft
}

// An imported spec has no approval record, its status says it was approved.
func TestAnswersOfAnImportedApprovedSpecStayFrozen(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	admin := writer
	admin.Admin = true
	const origin = `"origin":{"author":"old","created_at":"2026-01-02T03:04:05Z"}`
	line := `{"external_ref":"x:0","name":"s","title":"s","status":"approved",` + origin + `,"decisions":[{"external_ref":"x:1","question":"q?","options":["a","b"],"recommended":-1,"chosen":0,"decided":{"author":"old","created_at":"2026-01-02T03:04:05Z"},` + origin + `}]}`
	must(e.AdminImportOrigin(ctx, admin, strings.NewReader(line)))
	d := must(e.ListDecisions(ctx, writer, sdd.DecisionFilter{Spec: "s"}))[0]
	must(e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: "new"}))
	if s := must(e.GetSpec(ctx, writer, "s")).Spec.Status; s != sdd.SpecReview {
		t.Fatalf("status = %s", s)
	}
	_, err := choose(t, e, d.ID, 1)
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
