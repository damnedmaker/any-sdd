package engine

import (
	"context"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

// The issue methods are trusted worker APIs: no principal or role check, and
// never exposed through sdd.Service.

// LockIssues keeps a second worker out of the issue updates until unlock.
func (e *Engine) LockIssues(ctx context.Context) (func(), bool, error) {
	return e.st.LockIssues(ctx)
}

// IssueLinks returns the links of kind issue of tenant t.
func (e *Engine) IssueLinks(ctx context.Context, t sdd.TenantID) (out []sdd.IssueLink, err error) {
	err = e.st.Read(ctx, func(tx *store.Tx) error {
		out, err = tx.IssueLinks(ctx, t)
		return err
	})
	return out, err
}

// IssueUpdates returns what was written on the issues of tenant t.
func (e *Engine) IssueUpdates(ctx context.Context, t sdd.TenantID) (out []sdd.IssueUpdate, err error) {
	err = e.st.Read(ctx, func(tx *store.Tx) error {
		out, err = tx.IssueUpdates(ctx, t)
		return err
	})
	return out, err
}

// SaveIssueUpdate stores the state of one issue of tenant t.
func (e *Engine) SaveIssueUpdate(ctx context.Context, t sdd.TenantID, u sdd.IssueUpdate) error {
	return e.st.Tx(ctx, func(tx *store.Tx) error { return tx.SaveIssueUpdate(ctx, t, u) })
}

// DeleteIssueUpdate forgets an issue of tenant t.
func (e *Engine) DeleteIssueUpdate(ctx context.Context, t sdd.TenantID, issue string) error {
	return e.st.Tx(ctx, func(tx *store.Tx) error { return tx.DeleteIssueUpdate(ctx, t, issue) })
}
