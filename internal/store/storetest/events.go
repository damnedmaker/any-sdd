package storetest

import (
	"slices"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

func eventsFilters(t *testing.T, s *store.Store) {
	ctx := t.Context()
	one, two := mkSpec(t, s, tenantA, "one"), mkSpec(t, s, tenantA, "two")
	other := mkSpec(t, s, tenantB, "other")
	tk := mkTask(t, s, tenantA, one.ID, sdd.TaskInput{Title: "t"})
	appendEv := func(tenant sdd.TenantID, spec sdd.SpecID, entity sdd.Ref, kind sdd.EventKind) {
		write(t, s, func(tx *store.Tx) error {
			_, err := tx.AppendEvent(ctx, tenant, spec, sdd.Event{Entity: entity, Kind: kind, Actor: "alice",
				Detail: map[string]string{"k": string(kind)}})
			return err
		})
	}
	appendEv(tenantA, one.ID, one.Ref(), sdd.EvSpecCreated)
	appendEv(tenantB, other.ID, other.Ref(), sdd.EvSpecCreated)
	appendEv(tenantA, one.ID, tk.Ref(), sdd.EvTaskCreated)
	appendEv(tenantA, two.ID, two.Ref(), sdd.EvSpecCreated)

	var all []sdd.Event
	read(t, s, func(tx *store.Tx) (err error) {
		all, err = tx.Events(ctx, tenantA, store.EventQuery{})
		return err
	})
	if len(all) != 3 || all[0].Spec != "one" || all[0].Kind != sdd.EvSpecCreated || all[0].Detail["k"] != "spec_created" ||
		all[0].Actor != "alice" || all[0].At.IsZero() || all[1].Entity != tk.Ref() || all[2].Spec != "two" ||
		all[0].Seq >= all[1].Seq || all[1].Seq >= all[2].Seq {
		t.Fatalf("all events: %+v", all)
	}
	seqs := func(l []sdd.Event) (out []int64) {
		for _, e := range l {
			out = append(out, e.Seq)
		}
		return out
	}
	read(t, s, func(tx *store.Tx) error {
		for name, tc := range map[string]struct {
			q    store.EventQuery
			want []int64
		}{
			"after": {store.EventQuery{After: all[0].Seq}, []int64{all[1].Seq, all[2].Seq}},
			"limit": {store.EventQuery{Limit: 2}, []int64{all[0].Seq, all[1].Seq}},
			"spec":  {store.EventQuery{SpecID: one.ID}, []int64{all[0].Seq, all[1].Seq}},
			"task":  {store.EventQuery{Task: tk.ID}, []int64{all[1].Seq}},
			"until": {store.EventQuery{Until: all[1].Seq}, []int64{all[0].Seq, all[1].Seq}},
			"kind":  {store.EventQuery{Kind: sdd.EvTaskCreated}, []int64{all[1].Seq}},
		} {
			l, err := tx.Events(ctx, tenantA, tc.q)
			if err != nil {
				return err
			}
			if got := seqs(l); !slices.Equal(got, tc.want) {
				t.Errorf("%s: %v, want %v", name, got, tc.want)
			}
		}
		return nil
	})
}

func ragCursorUpsert(t *testing.T, s *store.Store) {
	ctx := t.Context()
	write(t, s, func(tx *store.Tx) error {
		if seq, err := tx.RAGCursor(ctx, tenantA); seq != 0 || err != nil {
			t.Errorf("unset cursor: %d %v, want 0", seq, err)
		}
		if err := tx.SetRAGCursor(ctx, tenantA, 5); err != nil {
			return err
		}
		if err := tx.SetRAGCursor(ctx, tenantA, 9); err != nil {
			return err
		}
		return tx.SetRAGCursor(ctx, tenantB, 1)
	})
	read(t, s, func(tx *store.Tx) error {
		if seq, err := tx.RAGCursor(ctx, tenantA); seq != 9 || err != nil {
			t.Errorf("cursor A: %d %v, want 9", seq, err)
		}
		if seq, err := tx.RAGCursor(ctx, tenantB); seq != 1 || err != nil {
			t.Errorf("cursor B: %d %v, want 1", seq, err)
		}
		return nil
	})
}

func ragBacklog(t *testing.T, s *store.Store) {
	ctx := t.Context()
	a, b := mkSpec(t, s, tenantA, "a"), mkSpec(t, s, tenantB, "b")
	appendEv := func(tenant sdd.TenantID, sp sdd.Spec) (seq int64) {
		write(t, s, func(tx *store.Tx) (err error) {
			seq, err = tx.AppendEvent(ctx, tenant, sp.ID, sdd.Event{Entity: sp.Ref(), Kind: sdd.EvSpecCreated, Actor: "alice"})
			return err
		})
		return seq
	}
	first := appendEv(tenantA, a)
	appendEv(tenantB, b)
	appendEv(tenantA, a)
	backlog := func(name string, tenant sdd.TenantID, pushed bool, want int64) {
		read(t, s, func(tx *store.Tx) error {
			at, events, err := tx.RAGBacklog(ctx, tenant)
			if err != nil || at.IsZero() == pushed || events != want {
				t.Errorf("%s: pushed %v, events %d, err %v; want pushed %t, events %d", name, at, events, err, pushed, want)
			}
			return nil
		})
	}
	backlog("no cursor", tenantA, false, 2)
	write(t, s, func(tx *store.Tx) error { return tx.SetRAGCursor(ctx, tenantA, first) })
	backlog("cursor set", tenantA, true, 1)
	backlog("second tenant", tenantB, false, 1)
}
