package store

import (
	"context"
	"strings"
	"time"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// IssueLinks returns the links of kind issue of the tenant, oldest first.
func (tx *Tx) IssueLinks(ctx context.Context, t sdd.TenantID) ([]sdd.IssueLink, error) {
	return collect(ctx, tx, func(r scanner) (l sdd.IssueLink, err error) {
		err = r.Scan(&l.URL, &l.Spec, &l.Task)
		return l, err
	}, `SELECT l.url, s.status, COALESCE(k.status, '') FROM links l
		JOIN specs s ON s.tenant_id = l.tenant_id AND s.id = l.spec_id
		LEFT JOIN tasks k ON k.tenant_id = l.tenant_id AND k.id = l.task_id
		WHERE l.tenant_id = ? AND l.kind = 'issue' ORDER BY l.id`, t)
}

// IssueUpdates returns what was written on the issues of the tenant.
func (tx *Tx) IssueUpdates(ctx context.Context, t sdd.TenantID) ([]sdd.IssueUpdate, error) {
	return collect(ctx, tx, func(r scanner) (u sdd.IssueUpdate, err error) {
		var labels string
		var next int64
		err = r.Scan(&u.Issue, &labels, &u.Attempts, &next, &u.LastError, ts{&u.UpdatedAt})
		if labels != "" {
			u.Labels = strings.Split(labels, ",")
		}
		if next != 0 {
			u.NextAttempt = time.UnixMilli(next).UTC()
		}
		return u, err
	}, `SELECT issue, labels, attempts, next_attempt_at, last_error, updated_at FROM issue_updates WHERE tenant_id = ? ORDER BY issue`, t)
}

// SaveIssueUpdate inserts or replaces the row of u.Issue.
func (tx *Tx) SaveIssueUpdate(ctx context.Context, t sdd.TenantID, u sdd.IssueUpdate) error {
	var next int64
	if !u.NextAttempt.IsZero() {
		next = u.NextAttempt.UnixMilli()
	}
	_, err := tx.exec(ctx, `INSERT INTO issue_updates (tenant_id, issue, labels, attempts, next_attempt_at, last_error) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id, issue) DO UPDATE SET labels = excluded.labels, attempts = excluded.attempts,
		next_attempt_at = excluded.next_attempt_at, last_error = excluded.last_error, updated_at = {now}`,
		t, u.Issue, strings.Join(u.Labels, ","), u.Attempts, next, u.LastError)
	return err
}

// DeleteIssueUpdate forgets an issue that carries no label any more.
func (tx *Tx) DeleteIssueUpdate(ctx context.Context, t sdd.TenantID, issue string) error {
	_, err := tx.exec(ctx, `DELETE FROM issue_updates WHERE tenant_id = ? AND issue = ?`, t, issue)
	return err
}
