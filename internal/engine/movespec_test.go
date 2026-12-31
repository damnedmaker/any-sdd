package engine_test

import (
	"testing"

	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// The any-rag push of the new tenant finds a moved spec by an event newer than
// all it has seen: the events that came along keep their old seqs.
func TestAdminMoveSpecIsTheNewestEventOfTheNewTenant(t *testing.T) {
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		from := sdd.Principal{Subject: "root", TenantID: "from", AllGroups: true, Admin: true}
		to := from
		to.TenantID = "to"
		must(e.CreateSpec(ctx, from, sdd.SpecInput{Name: "alpha", Title: "A"}))
		must(e.CreateSpec(ctx, to, sdd.SpecInput{Name: "other", Title: "O"}))
		seen := must(e.History(ctx, to, sdd.HistoryFilter{}))
		for _, dryRun := range []bool{true, false} {
			must(e.AdminMoveSpec(ctx, from, "alpha", "to", dryRun))
			evs := must(e.History(ctx, to, sdd.HistoryFilter{After: seen[len(seen)-1].Seq}))
			if dryRun && len(evs) != 0 {
				t.Fatalf("the dry run left %v", evs)
			}
			if !dryRun && (len(evs) != 1 || evs[0].Kind != sdd.EvSpecMoved || evs[0].Spec != "alpha" || evs[0].Detail[sdd.DetailFromTenant] != "from") {
				t.Fatalf("new events %v, want the move of alpha", evs)
			}
		}
	})
}

func TestAdminMoveSpecTakesItsTodos(t *testing.T) {
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		from := sdd.Principal{Subject: "root", TenantID: "from", AllGroups: true, Admin: true}
		to := from
		to.TenantID = "to"
		must(e.CreateSpec(ctx, from, sdd.SpecInput{Name: "alpha", Title: "A"}))
		must(e.AddTodo(ctx, from, "alpha", todoIn))
		must(e.AdminMoveSpec(ctx, from, "alpha", "to", false))
		if got := must(e.ListTodos(ctx, to, sdd.TodoFilter{})); len(got) != 1 || got[0].Spec != "alpha" {
			t.Fatalf("to-dos = %+v", got)
		}
	})
}
