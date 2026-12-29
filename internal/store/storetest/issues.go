package storetest

import (
	"slices"
	"testing"
	"time"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

func issueState(t *testing.T, s *store.Store) {
	ctx := t.Context()
	unlock, ok, err := s.LockIssues(ctx)
	if err != nil || !ok {
		t.Fatalf("lock: %v %v", ok, err)
	}
	if _, ok, err := s.LockIssues(ctx); err != nil || ok {
		t.Errorf("a second worker got the lock: %v %v", ok, err)
	}
	unlock()
	if unlock, ok, err = s.LockIssues(ctx); err != nil || !ok {
		t.Fatalf("lock after unlock: %v %v", ok, err)
	}
	unlock()
	sp, task := addSpec(t, s, tenantA, "issues")
	write(t, s, func(tx *store.Tx) error {
		for _, l := range []struct {
			task sdd.TaskID
			kind sdd.LinkKind
			url  string
		}{{0, sdd.LinkIssue, "https://example.com/1"}, {task.ID, sdd.LinkIssue, "https://example.com/2"}, {0, sdd.LinkCommit, "https://example.com/3"}} {
			if _, err := tx.InsertLink(ctx, tenantA, sp.ID, l.task, sdd.LinkInput{Kind: l.kind, URL: l.url}, "alice"); err != nil {
				return err
			}
		}
		u := sdd.IssueUpdate{Issue: "example.com/o/r#1", Labels: []string{"a", "b"}, Attempts: 1, NextAttempt: time.UnixMilli(5).UTC(), LastError: "no"}
		if err := tx.SaveIssueUpdate(ctx, tenantA, u); err != nil {
			return err
		}
		u.Labels, u.Attempts, u.NextAttempt, u.LastError = []string{"b"}, 0, time.Time{}, ""
		return tx.SaveIssueUpdate(ctx, tenantA, u)
	})
	read(t, s, func(tx *store.Tx) error {
		links, err := tx.IssueLinks(ctx, tenantA)
		if err != nil {
			return err
		}
		if want := []sdd.IssueLink{{URL: "https://example.com/1", Spec: sdd.SpecDraft}, {URL: "https://example.com/2", Spec: sdd.SpecDraft, Task: sdd.TaskTodo}}; !slices.Equal(links, want) {
			t.Errorf("links %+v, want %+v", links, want)
		}
		rows, err := tx.IssueUpdates(ctx, tenantA)
		if len(rows) != 1 || rows[0].Attempts != 0 || len(rows[0].Labels) != 1 || !rows[0].NextAttempt.IsZero() || rows[0].UpdatedAt.IsZero() {
			t.Errorf("rows %+v", rows)
		}
		return err
	})
	write(t, s, func(tx *store.Tx) error { return tx.DeleteIssueUpdate(ctx, tenantA, "example.com/o/r#1") })
}
