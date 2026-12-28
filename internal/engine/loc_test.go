package engine_test

import (
	"testing"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// The total is base plus chosen options, a range while questions are open, with
// follow-ups counted only under their parent option.
func TestSpecEstimateOfLinesChanged(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	n := func(v int) *int { return &v }
	want := func(step, total string) {
		t.Helper()
		got := ""
		if l := must(e.GetSpec(ctx, writer, "s")).Spec.LOC; l != nil {
			got = l.String()
		}
		listed := ""
		if l := must(e.ListSpecs(ctx, writer, sdd.SpecFilter{}))[0].LOC; l != nil {
			listed = l.String()
		}
		if got != total || listed != total {
			t.Errorf("%s: total %q, listed %q, want %q", step, got, listed, total)
		}
	}
	add := func(in sdd.DecisionInput) sdd.Decision {
		t.Helper()
		in.Question, in.Recommended, in.Chosen = "q?", -1, -1
		return must(e.AddDecision(ctx, writer, "s", in))
	}

	must(e.CreateSpec(ctx, writer, sdd.SpecInput{Name: "s", Title: "T"}))
	root := add(sdd.DecisionInput{Options: []string{"a", "b"}})
	want("nothing estimated", "")
	must(e.UpdateSpec(ctx, writer, "s", sdd.SpecPatch{BaseLOC: n(100)}))
	want("base only", "+100")
	must(e.Decide(ctx, writer, root.ID, sdd.DecideInput{Options: []sdd.OptionEdit{{ID: 1, Text: "a", LOC: n(10)}, {ID: 2, Text: "b", LOC: n(-150)}}}))
	want("open", "-50 to +110")
	add(sdd.DecisionInput{Options: []string{"x", "y"}, OptionLOC: []*int{n(1), n(5)}, Parent: root.ID, ParentOption: 1})
	other := add(sdd.DecisionInput{Options: []string{"x", "y"}, OptionLOC: []*int{n(1000), nil}})
	want("follow-up and second question", "-50 to +1115")
	must(e.Decide(ctx, writer, other.ID, sdd.DecideInput{Withdraw: true}))
	want("withdrawn", "-50 to +115")
	must(choose(t, e, root.ID, 1))
	want("follow-up locked", "-50")
	must(choose(t, e, root.ID, 0))
	want("follow-up unlocked", "+111 to +115")
	// an options edit without loc keeps the stored estimate
	d := must(e.Decide(ctx, writer, root.ID, sdd.DecideInput{Options: []sdd.OptionEdit{{ID: 2, Text: "b2"}, {ID: 1, Text: "a2"}}}))
	if d.LOC(0) == nil || *d.LOC(0) != -150 || *d.LOC(1) != 10 {
		t.Errorf("estimates after a reorder = %v", d.OptionLOC)
	}
	must(e.Decide(ctx, writer, root.ID, sdd.DecideInput{Answer: "neither"}))
	want("own answer", "+100")
	must(e.CreateSpec(ctx, writer, sdd.SpecInput{Name: "n", Title: "T"}))
	d = must(e.AddDecision(ctx, writer, "n", sdd.DecisionInput{Question: "q?", Options: []string{"a", "b"}, OptionLOC: []*int{n(1), nil}, Recommended: -1, Chosen: -1}))
	must(e.Decide(ctx, writer, d.ID, sdd.DecideInput{Answer: "neither"}))
	if l := must(e.GetSpec(ctx, writer, "n")).Spec.LOC; l != nil {
		t.Errorf("total with no reachable estimate and no base = %v", l)
	}
}

// An agent may correct estimates without owning the spec, also on an answered
// question of an approved spec; nothing else of the decision changes.
func TestAgentCorrectsEstimates(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	n := func(v int) *int { return &v }
	agent := who(tenantA, "w", "ap")
	agent.Agent, agent.Session = "kagent/impl", "s1"
	fix := func(id int64, loc int, text, note string) (sdd.Decision, error) {
		return e.Decide(ctx, agent, id, sdd.DecideInput{Note: note, Options: []sdd.OptionEdit{{ID: 1, Text: text, LOC: n(loc)}, {ID: 2, Text: "b"}}})
	}

	inReview(t, e, "draft")
	open := newDecision(t, e, "draft", "open?")
	if d := must(fix(open.ID, 7, "a", "")); d.LOC(0) == nil || *d.LOC(0) != 7 || d.State != "open" {
		t.Errorf("open decision after the correction = %+v", d)
	}

	approved(t, e, "s")
	decided := newDecision(t, e, "s", "decided?")
	before := must(choose(t, e, decided.ID, 0))
	d := must(fix(decided.ID, 9, "a", ""))
	if d.LOC(0) == nil || *d.LOC(0) != 9 || d.Chosen != 0 || d.DecidedBy != before.DecidedBy || d.State != before.State {
		t.Errorf("decided decision after the correction = %+v", d)
	}
	if got := must(e.GetSpec(ctx, writer, "s")).Spec.Status; got != sdd.SpecApproved {
		t.Errorf("status = %s", got)
	}
	for _, c := range []struct{ text, note string }{{"a2", ""}, {"a", "why"}} {
		if _, err := fix(decided.ID, 11, c.text, c.note); err == nil {
			t.Errorf("an edit of text %q, note %q passed as an estimate correction", c.text, c.note)
		}
	}
}
