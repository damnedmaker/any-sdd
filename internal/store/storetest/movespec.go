package storetest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

const tenantC sdd.TenantID = "c"

func moveSpec(t *testing.T, s *store.Store, to sdd.TenantID) (rows map[string]int64, err error) {
	t.Helper()
	err = s.Tx(t.Context(), func(tx *store.Tx) error {
		if err := tx.LockTables(t.Context()); err != nil {
			return err
		}
		sp, err := tx.SpecByName(t.Context(), tenantA, "spec-a")
		if err != nil {
			return err
		}
		rows, err = tx.MoveSpecTenant(t.Context(), tenantA, to, sp)
		return err
	})
	return rows, err
}

// addSpec creates a spec with a task and returns both.
func addSpec(t *testing.T, s *store.Store, tenant sdd.TenantID, name string) (sp sdd.Spec, task sdd.Task) {
	t.Helper()
	write(t, s, func(tx *store.Tx) (err error) {
		if sp, err = tx.InsertSpec(t.Context(), tenant, sdd.SpecInput{Name: name, Title: "T"}, "alice"); err != nil {
			return err
		}
		task, err = tx.InsertTask(t.Context(), tenant, sp.ID, sdd.TaskInput{Title: "stays"}, "alice")
		return err
	})
	return sp, task
}

// moveSpecMovesEveryTable expects every row of tenant a, in whatever table, to
// change its tenant and nothing else. TestBackupCoversEverySchemaColumn and
// backupRoundTrip make a new table part of Fill and Dump, so one the move
// forgets fails here. A table that belongs to the tenant itself, not to a spec,
// is named below.
func moveSpecMovesEveryTable(t *testing.T, s *store.Store) {
	Fill(t, s)
	addSpec(t, s, tenantC, "top")
	want := Dump(t, s)
	counts := map[string]int64{}
	for _, r := range want {
		if r.Row["tenant_id"] != string(tenantA) || r.Table == "rag_cursor" || r.Table == "issue_updates" {
			continue
		}
		counts[r.Table]++
		r.Row["tenant_id"] = string(tenantC)
		if r.Table == "specs" {
			r.Row["priority"] = int64(2) // below "top"
		}
	}
	stays, stayingTask := addSpec(t, s, tenantA, "stays")
	for _, r := range Dump(t, s) {
		if r.Table == "specs" && r.Row["id"] == int64(stays.ID) || r.Table == "tasks" && r.Row["id"] == int64(stayingTask.ID) {
			want = append(want, r)
		}
	}
	rows, err := moveSpec(t, s, tenantC)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(rows) != fmt.Sprint(counts) {
		t.Errorf("moved %v, want %v", rows, counts)
	}
	got := Dump(t, s)
	byText := func(a, b Row) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) }
	slices.SortFunc(got, byText)
	slices.SortFunc(want, byText)
	Equal(t, got, want)
}

func moveSpecRefusals(t *testing.T, s *store.Store) {
	Fill(t, s)
	other, otherTask := addSpec(t, s, tenantA, "other")
	addSpec(t, s, tenantC, "spec-a")
	var own sdd.Spec
	var ownTask sdd.Task
	write(t, s, func(tx *store.Tx) (err error) {
		if own, err = tx.SpecByName(t.Context(), tenantA, "spec-a"); err != nil {
			return err
		}
		ownTask, err = tx.TaskByExternalRef(t.Context(), tenantA, "ext-task")
		return err
	})
	task := func(k sdd.Task) sdd.Ref { return sdd.Ref{Type: sdd.NodeTask, ID: int64(k.ID)} }
	refused := func(name string, to sdd.TenantID, want error, text string) {
		t.Helper()
		before := Dump(t, s)
		if _, err := moveSpec(t, s, to); !errors.Is(err, want) || !strings.Contains(err.Error(), text) {
			t.Errorf("%s: err %v, want %v with %q", name, err, want, text)
		}
		Equal(t, Dump(t, s), before)
	}
	refused("name taken", tenantC, sdd.ErrExists, "spec spec-a in tenant c")
	refused("external_ref taken", tenantB, sdd.ErrExists, "external_ref")
	for _, e := range []sdd.Edge{
		{From: own.Ref(), Relation: sdd.RelDependsOn, To: other.Ref()},
		{From: other.Ref(), Relation: sdd.RelDependsOn, To: own.Ref()},
		{From: task(ownTask), Relation: sdd.RelDependsOn, To: task(otherTask)},
		{From: task(otherTask), Relation: sdd.RelDependsOn, To: task(ownTask)},
	} {
		edit := func(f func(ctx context.Context, tx *store.Tx) error) {
			write(t, s, func(tx *store.Tx) error { return f(t.Context(), tx) })
		}
		edit(func(ctx context.Context, tx *store.Tx) error { return tx.InsertEdge(ctx, tenantA, e, "alice") })
		text := fmt.Sprintf("%s %s %s", e.From, e.Relation, e.To)
		refused(text, "d", sdd.ErrConflict, text)
		edit(func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.DeleteEdge(ctx, tenantA, e)
			return err
		})
	}
}
