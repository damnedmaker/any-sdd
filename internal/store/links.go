package store

import (
	"context"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

const linkSelect = `SELECT l.id, s.name, l.task_id, l.kind, l.url, l.created_by, l.created_at
	FROM links l JOIN specs s ON s.tenant_id = l.tenant_id AND s.id = l.spec_id WHERE l.tenant_id = ?`

func scanLink(r scanner) (sdd.Link, error) {
	var l sdd.Link
	var task int64
	err := r.Scan(&l.ID, &l.Spec, &task, &l.Kind, &l.URL, &l.CreatedBy, ts{&l.CreatedAt})
	l.Task = taskRef(task)
	return l, err
}

// InsertLink adds a link on spec (task 0) or one of its tasks. The same URL
// twice on one of them is sdd.ErrExists.
func (tx *Tx) InsertLink(ctx context.Context, t sdd.TenantID, spec sdd.SpecID, task sdd.TaskID, in sdd.LinkInput, by string) (sdd.Link, error) {
	var id int64
	err := tx.row(ctx, `INSERT INTO links (tenant_id, spec_id, task_id, kind, url, created_by) VALUES (?, ?, ?, ?, ?, ?) RETURNING id`,
		t, spec, task, in.Kind, in.URL, by).Scan(&id)
	if isUnique(err) {
		return sdd.Link{}, sdd.Exists("link %s", in.URL)
	}
	if err != nil {
		return sdd.Link{}, err
	}
	return tx.GetLink(ctx, t, id)
}

// GetLink returns the link with id, else sdd.ErrNotFound.
func (tx *Tx) GetLink(ctx context.Context, t sdd.TenantID, id int64) (sdd.Link, error) {
	l, err := scanLink(tx.row(ctx, linkSelect+` AND l.id = ?`, t, id))
	return l, notFound(err, sdd.NotFound("link %d", id))
}

// ListLinks returns the links of one task of spec, or with task 0 those of the
// spec and of all its tasks, oldest first.
func (tx *Tx) ListLinks(ctx context.Context, t sdd.TenantID, spec sdd.SpecID, task sdd.TaskID) ([]sdd.Link, error) {
	return collect(ctx, tx, scanLink, linkSelect+` AND l.spec_id = ? AND (? = 0 OR l.task_id = ?) ORDER BY l.id`, t, spec, task, task)
}

// DeleteLink removes the link with id.
func (tx *Tx) DeleteLink(ctx context.Context, t sdd.TenantID, id int64) error {
	n, err := tx.exec(ctx, `DELETE FROM links WHERE tenant_id = ? AND id = ?`, t, id)
	if err == nil && n == 0 {
		return sdd.NotFound("link %d", id)
	}
	return err
}
