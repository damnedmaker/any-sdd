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
}
