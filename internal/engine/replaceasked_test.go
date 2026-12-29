package engine_test

import (
	"testing"

	"github.com/szymonrychu/any-sdd/internal/engine"
	"github.com/szymonrychu/any-sdd/internal/sdd"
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

	// an existing newer open question does as well
	ask(t, e, next.ID)
	other := newDecision(t, e, "s", "other?")
	must(e.Decide(ctx, agent, next.ID, sdd.DecideInput{ReplacedBy: other.ID}))
	if got := openIDs(t, e); len(got) != 1 || got[0] != other.ID {
		t.Errorf("open = %v, want [%d]", got, other.ID)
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
		target string
		in     sdd.DecisionInput
	}{
		"answered":            {"s", input(func(in *sdd.DecisionInput) { in.Chosen = 0 })},
		"follow-up":           {"s", input(func(in *sdd.DecisionInput) { in.Parent, in.ParentOption = root.ID, 1 })},
		"unlocked follow-up":  {"s", input(func(in *sdd.DecisionInput) { in.Parent, in.ParentOption = decided.ID, 1 })},
		"on a task":           {task.Ref().String(), open2(old.ID)},
		"on another spec":     {"p", open2(old.ID)},
		"parent of follow-up": {"s", open2(parent.ID)},
		"not asked":           {"s", open2(newer.ID)},
	} {
		t.Run("replaces/"+name, func(t *testing.T) {
			if _, err := e.AddDecision(ctx, agent, tc.target, tc.in); err == nil {
				t.Error("accepted")
			}
		})
	}
	for name, by := range map[string]int64{
		"itself": old.ID, "older": older.ID, "locked": locked.ID, "decided": decided.ID, "other spec": elsewhere.ID,
		"on a task": onTask.ID, "retired": gone.ID, "missing": 9999,
	} {
		t.Run("replaced_by/"+name, func(t *testing.T) {
			if _, err := e.Decide(ctx, agent, old.ID, sdd.DecideInput{ReplacedBy: by}); err == nil {
				t.Error("accepted")
			}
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
