package engine_test

import (
	"slices"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// specReads returns spec "s" as ListSpecs and as GetSpec answer it.
func specReads(t *testing.T, e *engine.Engine) map[string]sdd.Spec {
	t.Helper()
	out := map[string]sdd.Spec{"get": must(e.GetSpec(t.Context(), writer, "s")).Spec}
	for _, s := range must(e.ListSpecs(t.Context(), writer, sdd.SpecFilter{})) {
		if s.Name == "s" {
			out["list"] = s
		}
	}
	return out
}

func TestSpecReadsCarryOpenDecisionsOldestFirst(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	task := newTask(t, e, "s", "a", 0)
	first := newDecision(t, e, "s", "first?")
	answered := newDecision(t, e, "s", "answered?")
	must(choose(t, e, answered.ID, 0))
	withdrawn := newDecision(t, e, "s", "withdrawn?")
	must(e.Decide(ctx, writer, withdrawn.ID, sdd.DecideInput{Withdraw: true}))
	asked := newDecision(t, e, "s", "asked?")
	must(e.Decide(ctx, writer, asked.ID, sdd.DecideInput{Ask: "what is x?"}))
	must(e.AddDecision(ctx, writer, "s", sdd.DecisionInput{Question: "locked?", Options: []string{"x", "y"}, Recommended: -1, Chosen: -1, Parent: first.ID, ParentOption: 2}))
	onTask := must(e.AddDecision(ctx, writer, task.Ref().String(), sdd.DecisionInput{Question: "task?", Options: []string{"x", "y"}, Recommended: -1, Chosen: -1}))
	for read, s := range specReads(t, e) {
		if want := []int64{first.ID, asked.ID, onTask.ID}; !slices.Equal(s.OpenDecisions, want) {
			t.Errorf("%s: open decisions = %v, want %v", read, s.OpenDecisions, want)
		}
	}
}

func TestSpecReadsCarryOpenBlockerTasks(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	newTask(t, e, "s", "plain", 0)
	blocker := func(title string) sdd.TaskID {
		return must(e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: title, Kind: sdd.KindBlocker})).ID
	}
	todo, review, done, dropped := blocker("todo"), blocker("review"), blocker("done"), blocker("dropped")
	moveTask(t, e, review, sdd.TaskInProgress, sdd.TaskReview)
	moveTask(t, e, done, sdd.TaskInProgress, sdd.TaskReview, sdd.TaskDone)
	moveTask(t, e, dropped, sdd.TaskDropped)
	for read, s := range specReads(t, e) {
		if want := []sdd.TaskID{todo, review}; !slices.Equal(s.OpenBlockers, want) {
			t.Errorf("%s: open blockers = %v, want %v", read, s.OpenBlockers, want)
		}
	}
}

func TestListSpecsNamesWhatABlockedSpecWaitsFor(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	b := must(e.CreateSpec(ctx, writer, sdd.SpecInput{Name: "b", Title: "T"}))
	a := must(e.CreateSpec(ctx, writer, sdd.SpecInput{Name: "a", Title: "T"}))
	newDecision(t, e, "b", "open?")
	must(e.AddEdge(ctx, writer, dependsOn(a.Ref(), b.Ref())))
	specs := must(e.ListSpecs(ctx, writer, sdd.SpecFilter{}))
	i := slices.IndexFunc(specs, func(s sdd.Spec) bool { return s.Name == "a" })
	if i < 0 {
		t.Fatalf("spec a is not listed: %+v", specs)
	}
	if s := specs[i]; !slices.Equal(s.BlockedBy, []sdd.Ref{b.Ref()}) || len(s.OpenDecisions) != 0 {
		t.Errorf("a waits for %v with decisions %v, want only %v", s.BlockedBy, s.OpenDecisions, b.Ref())
	}
}
