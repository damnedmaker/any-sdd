package engine_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func open2(replaces int64) sdd.DecisionInput {
	return sdd.DecisionInput{Question: "better?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Replaces: replaces}
}

func ask(t *testing.T, e *engine.Engine, id int64) {
	t.Helper()
	must(e.Decide(t.Context(), writer, id, sdd.DecideInput{Ask: "why?"}))
}

// An agent without the right to answer may replace a question a person asked
// more about, by a new open question of the same target (decision 2887).
func TestAnyAgentReplacesAnAskedQuestion(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	agent := agentOf("kagent/impl", "s1")
	old := must(e.AddDecision(ctx, writer, "s", sdd.DecisionInput{Question: "q?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Note: "why it was asked"}))
	ask(t, e, old.ID)

	_, err := e.Decide(ctx, agent, old.ID, sdd.DecideInput{Withdraw: true})
	wantErr(t, err, sdd.ErrForbidden)

	next := must(e.AddDecision(ctx, agent, "s", open2(old.ID)))
	for _, d := range must(e.ListDecisions(ctx, writer, sdd.DecisionFilter{Spec: "s"})) {
		if d.ID == old.ID && (d.ReplacedBy != next.ID || d.Note != "why it was asked" || d.InfoRequest != "why?") {
			t.Errorf("old = %+v", d)
		}
	}
	wantErr(t, approveIn(t, e, approver, "s"), sdd.ErrConflict)

	// the new one was not asked about: it stays, whatever the agent tries
	_, err = e.Decide(ctx, agent, next.ID, sdd.DecideInput{Withdraw: true})
	wantErr(t, err, sdd.ErrForbidden)
	_, err = e.AddDecision(ctx, agent, "s", open2(next.ID))
	wantErr(t, err, sdd.ErrForbidden)
	// and the agent cannot open that door itself
	_, err = e.Decide(ctx, agent, next.ID, sdd.DecideInput{Ask: "really?"})
	wantErr(t, err, sdd.ErrForbidden)

	// no existing question stands in for a new one
	ask(t, e, next.ID)
	other := newDecision(t, e, "s", "other?")
	_, err = e.Decide(ctx, agent, next.ID, sdd.DecideInput{ReplacedBy: other.ID})
	wantErr(t, err, sdd.ErrForbidden)
	if got := openIDs(t, e); len(got) != 2 {
		t.Errorf("open = %v, want %d and %d", got, next.ID, other.ID)
	}
}

// A spec sent back to review after an approval keeps its answers frozen, and
// an asked question added since can still be replaced by any agent.
func TestAnAskedQuestionOnASpecSentBackIsReplaced(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	decided := newDecision(t, e, "s", "decided?")
	must(choose(t, e, decided.ID, 0))
	approve(t, e)
	must(e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: "new"}))
	old := newDecision(t, e, "s", "asked?")
	ask(t, e, old.ID)
	if v := must(e.GetSpec(ctx, writer, "s")); v.Spec.Status != sdd.SpecReview || !v.AnswersFrozen {
		t.Fatalf("status %s, frozen %v", v.Spec.Status, v.AnswersFrozen)
	}
	agent := agentOf("kagent/impl", "s1")

	_, err := e.AddDecision(ctx, agent, "s", open2(decided.ID))
	wantErr(t, err, sdd.ErrForbidden)
	next := must(e.AddDecision(ctx, agent, "s", open2(old.ID)))
	if got := openIDs(t, e); !slices.Equal(got, []int64{next.ID}) {
		t.Errorf("open = %v, want %d", got, next.ID)
	}
	wantErr(t, approveIn(t, e, approver, "s"), sdd.ErrConflict)
}

func TestAgentWithTheRightStillAsks(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	task := must(e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: "t", Labels: []string{sdd.LabelResearch}}))
	owner := agentOf("kagent/impl", "s1")
	must(e.UpdateTask(ctx, owner, task.ID, taskStatus(sdd.TaskInProgress)))
	grouped := who(tenantA, "w", "solo")
	grouped.Agent = "kagent/other"
	for name, p := range map[string]sdd.Principal{"started a task": owner, "approval group": grouped} {
		d, err := e.Decide(ctx, p, newDecision(t, e, "s", name+"?").ID, sdd.DecideInput{Ask: "why?"})
		if err != nil || d.InfoRequest != "why?" {
			t.Errorf("%s: info request %q, %v", name, d.InfoRequest, err)
		}
	}
}

func TestAskedQuestionReplacementFailsClosed(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	inReview(t, e, "p")
	task := must(e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: "t"}))
	agent := agentOf("kagent/impl", "s1")

	older := newDecision(t, e, "s", "older?")
	old := newDecision(t, e, "s", "asked?")
	ask(t, e, old.ID)
	root := newDecision(t, e, "s", "root?")
	locked := must(addUnder(t, e, "s", root.ID, 1))
	decided := newDecision(t, e, "s", "decided?")
	must(choose(t, e, decided.ID, 0))
	elsewhere := newDecision(t, e, "p", "elsewhere?")
	onTask := newDecision(t, e, task.Ref().String(), "on the task?")
	gone := newDecision(t, e, "s", "gone?")
	must(e.Decide(ctx, writer, gone.ID, sdd.DecideInput{Withdraw: true}))
	parent := newDecision(t, e, "s", "parent?")
	ask(t, e, parent.ID)
	must(addUnder(t, e, "s", parent.ID, 1))
	newer := newDecision(t, e, "s", "newer?")

	input := func(mod func(*sdd.DecisionInput)) sdd.DecisionInput {
		in := open2(old.ID)
		mod(&in)
		return in
	}
	before := openIDs(t, e)
	for name, tc := range map[string]struct {
		target, why string
		in          sdd.DecisionInput
	}{
		"answered":            {"s", "not open", input(func(in *sdd.DecisionInput) { in.Chosen = 0 })},
		"follow-up":           {"s", "is a follow-up", input(func(in *sdd.DecisionInput) { in.Parent, in.ParentOption = root.ID, 1 })},
		"unlocked follow-up":  {"s", "is a follow-up", input(func(in *sdd.DecisionInput) { in.Parent, in.ParentOption = decided.ID, 1 })},
		"on a task":           {task.Ref().String(), "another spec or task", open2(old.ID)},
		"on another spec":     {"p", "belongs to spec s", open2(old.ID)},
		"parent of follow-up": {"s", "has follow-ups", open2(parent.ID)},
		"not asked":           {"s", "started a task", open2(newer.ID)},
	} {
		t.Run("replaces/"+name, func(t *testing.T) {
			if _, err := e.AddDecision(ctx, agent, tc.target, tc.in); err == nil || !strings.Contains(err.Error(), tc.why) {
				t.Errorf("err = %v, want one saying %q", err, tc.why)
			}
		})
	}
	for name, by := range map[string]int64{
		"itself": old.ID, "older": older.ID, "newer": newer.ID, "locked": locked.ID, "decided": decided.ID,
		"other spec": elsewhere.ID, "on a task": onTask.ID, "retired": gone.ID, "missing": 9999,
	} {
		t.Run("replaced_by/"+name, func(t *testing.T) {
			_, err := e.Decide(ctx, agent, old.ID, sdd.DecideInput{ReplacedBy: by})
			wantErr(t, err, sdd.ErrForbidden)
		})
	}
	if got := openIDs(t, e); len(got) != len(before) {
		t.Fatalf("open = %v, want %v", got, before)
	}
	// a locked question takes no replacement even when asked before it locked
	child := must(addUnder(t, e, "s", decided.ID, 1))
	ask(t, e, child.ID)
	must(choose(t, e, decided.ID, 1))
	_, err := e.AddDecision(ctx, agent, "s", open2(child.ID))
	wantErr(t, err, sdd.ErrConflict)
}
