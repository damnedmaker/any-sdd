package engine_test

import (
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// An agent removes (replaces, withdraws) a question only when it may answer
// it: it started a task of the spec and the question is not decided.
func TestAgentRemovesOnlyQuestionsItMayAnswer(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	task := must(e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: "t", Labels: []string{sdd.LabelResearch}}))
	agent := agentOf("kagent/impl", "s1")
	open, other := newDecision(t, e, "s", "open?"), newDecision(t, e, "s", "other?")
	decided := newDecision(t, e, "s", "decided?")
	must(choose(t, e, decided.ID, 0))
	zero := 0
	remove := map[string]func(id int64) error{
		"answer": func(id int64) error {
			_, err := e.Decide(ctx, agent, id, sdd.DecideInput{Chosen: &zero})
			return err
		},
		"withdraw": func(id int64) error {
			_, err := e.Decide(ctx, agent, id, sdd.DecideInput{Withdraw: true})
			return err
		},
		"replaced_by": func(id int64) error {
			_, err := e.Decide(ctx, agent, id, sdd.DecideInput{ReplacedBy: other.ID})
			return err
		},
		"replaces": func(id int64) error {
			_, err := e.AddDecision(ctx, agent, "s", sdd.DecisionInput{Question: "new?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Replaces: id})
			return err
		},
	}
	before := openIDs(t, e)
	for name, f := range remove {
		t.Run(name+" without a started task", func(t *testing.T) {
			wantErr(t, f(open.ID), sdd.ErrForbidden)
		})
	}
	if got := openIDs(t, e); len(got) != len(before) {
		t.Fatalf("open decisions = %v, want %v", got, before)
	}
	must(e.UpdateTask(ctx, agent, task.ID, taskStatus(sdd.TaskInProgress)))
	for name, f := range remove {
		if name == "answer" { // the same choice again is still not an agent's to give
			continue
		}
		t.Run(name+" a decided question", func(t *testing.T) {
			wantErr(t, f(decided.ID), sdd.ErrConflict)
		})
	}
	for _, name := range []string{"withdraw", "replaces"} {
		id := newDecision(t, e, "s", name+"?").ID
		if err := remove[name](id); err != nil {
			t.Errorf("%s of an open question by the owning agent: %v", name, err)
		}
	}
	if err := remove["replaced_by"](open.ID); err != nil {
		t.Errorf("replaced_by of an open question by the owning agent: %v", err)
	}
}

func TestTheOldReasonStaysReadable(t *testing.T) {
	zero := 0
	for name, in := range map[string]sdd.DecideInput{
		"chosen":    {Chosen: &zero},
		"answer":    {Answer: "neither"},
		"replaced":  {ReplacedBy: -1}, // set below
		"withdrawn": {Withdraw: true},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := newEngine(t)
			ctx := t.Context()
			newTask(t, e, "s", "t", 0)
			d := must(e.AddDecision(ctx, writer, "s", sdd.DecisionInput{Question: "q?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Note: "why it matters\nsecond line"}))
			if in.ReplacedBy != 0 {
				in.ReplacedBy = newDecision(t, e, "s", "newer?").ID
			}
			if got := must(e.Decide(ctx, writer, d.ID, in)); got.Note != "why it matters\nsecond line" {
				t.Errorf("note without a new one = %q", got.Note)
			}
		})
		t.Run(name+" with a note", func(t *testing.T) {
			e, _ := newEngine(t)
			ctx := t.Context()
			newTask(t, e, "s", "t", 0)
			d := must(e.AddDecision(ctx, writer, "s", sdd.DecisionInput{Question: "q?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Note: "why it matters"}))
			in := in
			if in.ReplacedBy != 0 {
				in.ReplacedBy = newDecision(t, e, "s", "newer?").ID
			}
			in.Note = "because"
			if got := must(e.Decide(ctx, writer, d.ID, in)); got.Note != "why it matters\n\nbecause" {
				t.Errorf("note = %q", got.Note)
			}
		})
	}
}

func TestAgentCannotRemoveALockedQuestion(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	task := must(e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: "t", Labels: []string{sdd.LabelResearch}}))
	agent := agentOf("kagent/impl", "s1")
	must(e.UpdateTask(ctx, agent, task.ID, taskStatus(sdd.TaskInProgress)))
	root, other := newDecision(t, e, "s", "root?"), newDecision(t, e, "s", "other?")
	child := must(addUnder(t, e, "s", root.ID, 1))
	_, err := e.Decide(ctx, agent, child.ID, sdd.DecideInput{Withdraw: true})
	wantErr(t, err, sdd.ErrConflict)
	_, err = e.Decide(ctx, agent, child.ID, sdd.DecideInput{ReplacedBy: other.ID})
	wantErr(t, err, sdd.ErrConflict)
	_, err = e.AddDecision(ctx, agent, "s", sdd.DecisionInput{Question: "new?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Replaces: child.ID})
	wantErr(t, err, sdd.ErrConflict)
	must(e.Decide(ctx, writer, child.ID, sdd.DecideInput{Withdraw: true}))
}

func TestTheStoredNoteIsNeverOverwritten(t *testing.T) {
	e, _ := newEngine(t)
	newTask(t, e, "s", "t", 0)
	d := newDecision(t, e, "s", "q?")
	for _, step := range []struct{ send, want string }{
		{"MVP", "MVP"},
		{"MVP", "MVP"},
		{"not the MVPs at all", "MVP\n\nnot the MVPs at all"},
		{"", "MVP\n\nnot the MVPs at all"},
	} {
		got := must(e.Decide(t.Context(), writer, d.ID, sdd.DecideInput{Answer: "x", Note: step.send}))
		if got.Note != step.want {
			t.Fatalf("after %q note = %q, want %q", step.send, got.Note, step.want)
		}
	}
	_, err := e.Decide(t.Context(), writer, d.ID, sdd.DecideInput{Answer: "x", Note: strings.Repeat("n", 8000)})
	wantErr(t, err, sdd.ErrInvalid)
}

func TestANoteSentWithAskIsAdded(t *testing.T) {
	e, _ := newEngine(t)
	newTask(t, e, "s", "t", 0)
	d := newDecision(t, e, "s", "q?")
	must(e.Decide(t.Context(), writer, d.ID, sdd.DecideInput{Ask: "cost?", Note: "why"}))
	if got := must(e.Decide(t.Context(), writer, d.ID, sdd.DecideInput{Ask: "time?"})); got.Note != "why" {
		t.Errorf("note = %q", got.Note)
	}
}

func TestAReplacedQuestionKeepsItsNote(t *testing.T) {
	e, _ := newEngine(t)
	newTask(t, e, "s", "t", 0)
	old := must(e.AddDecision(t.Context(), writer, "s", sdd.DecisionInput{Question: "q?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Note: "why it was asked"}))
	next := must(e.AddDecision(t.Context(), writer, "s", sdd.DecisionInput{Question: "q2?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Note: "new reason", Replaces: old.ID}))
	for _, d := range must(e.ListDecisions(t.Context(), writer, sdd.DecisionFilter{Spec: "s"})) {
		if want := map[int64]string{old.ID: "why it was asked", next.ID: "new reason"}[d.ID]; d.Note != want {
			t.Errorf("note of decision %d = %q, want %q", d.ID, d.Note, want)
		}
	}
}

func TestApprovalGroupAgentRemovesWithoutAStartedTask(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	agent := who(tenantA, "w", "solo")
	agent.Agent = "kagent/impl"
	decided := newDecision(t, e, "s", "decided?")
	must(choose(t, e, decided.ID, 0))
	_, err := e.Decide(ctx, agent, decided.ID, sdd.DecideInput{Withdraw: true})
	wantErr(t, err, sdd.ErrConflict)
	must(e.Decide(ctx, agent, newDecision(t, e, "s", "a?").ID, sdd.DecideInput{Withdraw: true}))
	old := newDecision(t, e, "s", "b?")
	must(e.AddDecision(ctx, agent, "s", sdd.DecisionInput{Question: "new?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Replaces: old.ID}))
}
