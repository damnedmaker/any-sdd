package storetest

import (
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/damnedmaker/any-sdd/internal/sdd"
	"github.com/damnedmaker/any-sdd/internal/store"
)

// Row is one exported row with its table.
type Row struct {
	Table string
	Row   map[string]any
}

// Fill writes at least one row into every backup table, in two tenants.
func Fill(t *testing.T, s *store.Store) {
	t.Helper()
	ctx := t.Context()
	for _, tenant := range []sdd.TenantID{tenantA, tenantB} {
		var sp sdd.Spec
		write(t, s, func(tx *store.Tx) (err error) {
			sp, err = tx.InsertSpec(ctx, tenant, sdd.SpecInput{Name: "spec-" + string(tenant), Title: "T", Labels: []string{"x"}, ExternalRef: "ext-spec", BaseLOC: new(-40)}, "alice")
			return err
		})
		write(t, s, func(tx *store.Tx) error {
			for _, in := range []sdd.DocInput{
				{Kind: sdd.DocPlan, Body: "plan <b> & \"q\"", Note: "n"},
				{Kind: sdd.DocResearch, Topic: "topic", Body: "r"},
				{Kind: sdd.DocImplPlan, Body: "i", ImplPlan: &sdd.ImplPlan{Goal: "g", Constraints: []string{"c1"}, ReviewFocus: []string{"f"}}},
				{Kind: sdd.DocRetro, Body: "retro"},
				{Kind: sdd.DocPlan, Body: "plan v2"},
				{Kind: "adr", Body: "adr v1"},
				{Kind: "adr", Body: "adr v2"},
			} {
				if _, err := tx.InsertDoc(ctx, tenant, sp.ID, in, "alice"); err != nil {
					return err
				}
			}
			if _, err := tx.InsertApproval(ctx, tenant, sp.ID, sdd.Approval{Verdict: sdd.VerdictApprove, By: "bob", Versions: map[sdd.DocKind]int{sdd.DocPlan: 2}}); err != nil {
				return err
			}
			a, err := tx.InsertTask(ctx, tenant, sp.ID, sdd.TaskInput{Title: "a", Assignee: "carol", Labels: []string{"l1", "l2"}, ExternalRef: "ext-task"}, "alice")
			if err != nil {
				return err
			}
			b, err := tx.InsertTask(ctx, tenant, sp.ID, sdd.TaskInput{Title: "b", Kind: sdd.KindBlocker}, "alice")
			if err != nil {
				return err
			}
			e := sdd.Edge{From: sdd.Ref{Type: sdd.NodeTask, ID: int64(b.ID)}, Relation: sdd.RelPartOf, To: sdd.Ref{Type: sdd.NodeTask, ID: int64(a.ID)}}
			if err := tx.InsertEdge(ctx, tenant, e, "alice"); err != nil {
				return err
			}
			if _, err := tx.InsertCard(ctx, tenant, sp.ID, sdd.CardInput{Kind: sdd.DocResearch, Topic: "topic", Title: "card", Body: "card body"}, "alice"); err != nil {
				return err
			}
			if _, err := tx.InsertComment(ctx, tenant, sp.ID, a.ID, "a comment", "bob"); err != nil {
				return err
			}
			d, err := tx.InsertTodo(ctx, tenant, sp.ID, sdd.TodoInput{Title: "todo", Body: "do it", Tasks: []sdd.Ref{{Type: sdd.NodeTask, ID: int64(a.ID)}}}, "alice")
			if err != nil {
				return err
			}
			if err := tx.SetTodo(ctx, tenant, d.ID, sdd.TodoDone, "done", "bob"); err != nil {
				return err
			}
			for _, task := range []sdd.TaskID{0, a.ID} {
				if _, err := tx.InsertLink(ctx, tenant, sp.ID, task, sdd.LinkInput{Kind: sdd.LinkCommit, URL: "https://example.com/c/1"}, "bob"); err != nil {
					return err
				}
			}
			if _, err := tx.InsertDecision(ctx, tenant, sp.ID, 0, sdd.DecisionInput{Question: "open?", Options: []string{"x", "y"}, OptionLOC: []*int{new(120), nil}, Recommended: 1, Chosen: -1}, "alice", "alice"); err != nil {
				return err
			}
			chosen, err := tx.InsertDecision(ctx, tenant, sp.ID, a.ID, sdd.DecisionInput{Question: "chosen?", Options: []string{"x", "y"}, Recommended: 0, Chosen: 0, Note: "n"}, "bob", "bob")
			if err != nil {
				return err
			}
			replaced, err := tx.InsertDecision(ctx, tenant, sp.ID, 0, sdd.DecisionInput{Question: "replaced?", Options: []string{"x", "y"}, Recommended: -1, Chosen: -1}, "alice", "alice")
			if err != nil {
				return err
			}
			if err := tx.RetireDecision(ctx, tenant, replaced.ID, chosen.ID, ""); err != nil {
				return err
			}
			withdrawn, err := tx.InsertDecision(ctx, tenant, sp.ID, 0, sdd.DecisionInput{Question: "withdrawn?", Options: []string{"x", "y"}, Recommended: -1, Chosen: -1}, "alice", "alice")
			if err != nil {
				return err
			}
			if err := tx.RetireDecision(ctx, tenant, withdrawn.ID, 0, "why"); err != nil {
				return err
			}
			if _, err := tx.AppendEvent(ctx, tenant, sp.ID, sdd.Event{Entity: sp.Ref(), Kind: "spec_created", Actor: "alice", Detail: map[string]string{"k": "v"}}); err != nil {
				return err
			}
			if _, err := tx.UpsertSubscription(ctx, tenant, sp.ID, "kagent/x", "s1", sdd.OriginReview, sdd.LevelWork, 1, "alice"); err != nil {
				return err
			}
			if err := tx.SaveIssueUpdate(ctx, tenant, sdd.IssueUpdate{Issue: "example.com/o/r#1", Labels: []string{"sdd: done"}, Attempts: 1, NextAttempt: time.UnixMilli(2), LastError: "status 500"}); err != nil {
				return err
			}
			return tx.SetRAGCursor(ctx, tenant, 1)
		})
	}
}

// Dump exports every row of s.
func Dump(t *testing.T, s *store.Store) []Row {
	t.Helper()
	var out []Row
	if err := s.ExportBackup(t.Context(), func(table string, row map[string]any) error {
		out = append(out, Row{table, row})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// Load imports rows into s.
func Load(t *testing.T, s *store.Store, rows []Row, replace bool) error {
	t.Helper()
	i := 0
	return s.ImportBackup(t.Context(), replace, func() (string, map[string]any, error) {
		if i == len(rows) {
			return "", nil, io.EOF
		}
		i++
		return rows[i-1].Table, rows[i-1].Row, nil
	})
}

// Equal fails t unless the dumps hold the same rows.
func Equal(t *testing.T, got, want []Row) {
	t.Helper()
	if !slices.EqualFunc(got, want, func(a, b Row) bool {
		if a.Table != b.Table || len(a.Row) != len(b.Row) {
			return false
		}
		for k, v := range a.Row {
			if w, ok := b.Row[k]; !ok || w != v {
				return false
			}
		}
		return true
	}) {
		t.Fatalf("dumps differ:\n got  %v\n want %v", got, want)
	}
}

func backupRoundTrip(t *testing.T, s *store.Store) {
	Fill(t, s)
	want := Dump(t, s)
	tables := map[string]bool{}
	for _, r := range want {
		tables[r.Table] = true
	}
	for _, name := range store.BackupTableNames() {
		if !tables[name] {
			t.Fatalf("Fill left table %s empty", name)
		}
	}
	if err := Load(t, s, want, true); err != nil {
		t.Fatal(err)
	}
	Equal(t, Dump(t, s), want)
	// Identity counters restart after the imported ids.
	var last sdd.SpecID
	for _, r := range want {
		if r.Table == "specs" {
			last = max(last, sdd.SpecID(r.Row["id"].(int64)))
		}
	}
	if sp := mkSpec(t, s, tenantA, "after"); sp.ID != last+1 {
		t.Fatalf("new spec id %d, want %d", sp.ID, last+1)
	}
	// Tasks and to-dos draw from one counter, past both after an import.
	var num int64
	for _, r := range want {
		if r.Table == "tasks" || r.Table == "todos" {
			num = max(num, r.Row["id"].(int64))
		}
	}
	if err := s.Tx(t.Context(), func(tx *store.Tx) error {
		sp, err := tx.SpecByName(t.Context(), tenantA, "after")
		if err != nil {
			return err
		}
		task, err := tx.InsertTask(t.Context(), tenantA, sp.ID, sdd.TaskInput{Title: "n"}, "alice")
		if err == nil && int64(task.ID) != num+1 {
			t.Errorf("new task id %d, want %d", task.ID, num+1)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func backupNeedsReplace(t *testing.T, s *store.Store) {
	Fill(t, s)
	want := Dump(t, s)
	if err := Load(t, s, want[:1], false); !errors.Is(err, sdd.ErrExists) {
		t.Fatalf("import into a non-empty store: %v", err)
	}
	Equal(t, Dump(t, s), want)
}

func backupRejectsBadRows(t *testing.T, s *store.Store) {
	cases := map[string][]Row{
		"unknown table":   {{"nope", map[string]any{}}},
		"missing column":  {{"rag_cursor", map[string]any{"tenant_id": "a", "seq": int64(1)}}},
		"wrong type":      {{"rag_cursor", map[string]any{"tenant_id": "a", "seq": "1", "updated_at": "2026-12-12T00:00:00.000000Z"}}},
		"tables reversed": {{"rag_cursor", map[string]any{"tenant_id": "a", "seq": int64(1), "updated_at": "2026-12-12T00:00:00.000000Z"}}, {"specs", map[string]any{}}},
	}
	for name, rows := range cases {
		if err := Load(t, s, rows, false); !errors.Is(err, sdd.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if got := Dump(t, s); len(got) != 0 {
		t.Fatalf("a refused import left rows: %v", got)
	}
}
