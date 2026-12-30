package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// MoveSpecTenant moves s with every row belonging to it from one tenant to
// another, where it gets the lowest rank, and returns the rows moved per table.
// Ids stay. The caller holds LockTables. It is sdd.ErrExists when the new
// tenant has the name or one of the external refs, and sdd.ErrConflict when an
// edge joins s or one of its tasks to a spec that stays behind.
func (tx *Tx) MoveSpecTenant(ctx context.Context, from, to sdd.TenantID, s sdd.Spec) (map[string]int64, error) {
	if _, err := tx.SpecByName(ctx, to, s.Name); err == nil {
		return nil, sdd.Exists("spec %s in tenant %s", s.Name, to)
	} else if !errors.Is(err, sdd.ErrNotFound) {
		return nil, err
	}
	if err := tx.checkNoOuterEdges(ctx, from, s); err != nil {
		return nil, err
	}
	rows, err := tx.moveRows(ctx, from, to, s.ID)
	if isUnique(err) {
		return nil, sdd.Exists("an external_ref of spec %s or its items in tenant %s", s.Name, to)
	}
	return rows, err
}

// checkNoOuterEdges refuses edges between s or its tasks and anything else.
func (tx *Tx) checkNoOuterEdges(ctx context.Context, t sdd.TenantID, s sdd.Spec) error {
	refs, err := collect(ctx, tx, func(r scanner) (sdd.Ref, error) {
		ref := sdd.Ref{Type: sdd.NodeTask}
		return ref, r.Scan(&ref.ID)
	}, `SELECT id FROM tasks WHERE tenant_id = ? AND spec_id = ?`, t, s.ID)
	if err != nil {
		return err
	}
	refs = append(refs, s.Ref())
	edges, err := tx.EdgesTouching(ctx, t, refs)
	if err != nil {
		return err
	}
	var outer []string
	for _, e := range edges {
		if !slices.Contains(refs, e.From) || !slices.Contains(refs, e.To) {
			outer = append(outer, fmt.Sprintf("%s %s %s", e.From, e.Relation, e.To))
		}
	}
	if outer != nil {
		return fmt.Errorf("%w: spec %s has links to what stays behind, remove them first: %s", sdd.ErrConflict, s.Name, strings.Join(outer, ", "))
	}
	return nil
}

// moveRows sets the tenant of every row of spec id. The foreign keys include
// the tenant and are checked at the end of a statement, so Postgres gets all
// the updates as one statement; SQLite defers the check to the commit.
func (tx *Tx) moveRows(ctx context.Context, from, to sdd.TenantID, id sdd.SpecID) (map[string]int64, error) {
	var names, with, counts []string
	var args []any
	moved := map[string]int64{}
	if !tx.pg {
		if _, err := tx.exec(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
			return nil, err
		}
	}
	for _, t := range BackupTables {
		set, setArgs, where, whereArgs := ``, []any{to}, `spec_id = ?`, []any{from, id}
		switch {
		case t.Name == "specs":
			set, setArgs = `, priority = (SELECT COALESCE(MAX(priority), 0) + 1 FROM specs WHERE tenant_id = ?)`, []any{to, to}
			where = `id = ?`
		case t.Name == "edges": // checkNoOuterEdges leaves only edges with both ends inside
			where = `(from_type = 'spec' AND from_id = ? OR from_type = 'task' AND from_id IN (SELECT id FROM tasks WHERE spec_id = ?))`
			whereArgs = []any{from, id, id}
		case !slices.ContainsFunc(t.Columns, func(c Column) bool { return c.Name == "spec_id" }):
			continue // rag_cursor and issue_updates belong to the tenant
		}
		q := `UPDATE ` + t.Name + ` SET tenant_id = ?` + set + ` WHERE tenant_id = ? AND ` + where
		if !tx.pg {
			n, err := tx.exec(ctx, q, append(setArgs, whereArgs...)...)
			if err != nil {
				return nil, fmt.Errorf("move %s: %w", t.Name, err)
			}
			moved[t.Name] = n
			continue
		}
		names = append(names, t.Name)
		with = append(with, `moved_`+t.Name+` AS (`+q+` RETURNING 1)`)
		counts = append(counts, `(SELECT COUNT(*) FROM moved_`+t.Name+`)`)
		args = append(append(args, setArgs...), whereArgs...)
	}
	if !tx.pg {
		return moved, nil
	}
	n := make([]int64, len(names))
	ptrs := make([]any, len(names))
	for i := range n {
		ptrs[i] = &n[i]
	}
	if err := tx.row(ctx, `WITH `+strings.Join(with, `, `)+` SELECT `+strings.Join(counts, `, `), args...).Scan(ptrs...); err != nil {
		return nil, err
	}
	for i, name := range names {
		moved[name] = n[i]
	}
	return moved, nil
}
