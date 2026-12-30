package engine

import (
	"context"
	"strconv"

	"github.com/damnedmaker/any-sdd/internal/sdd"
	"github.com/damnedmaker/any-sdd/internal/store"
)

// linkEvent keeps the URL in the history, which outlives a removed link.
func linkEvent(ctx context.Context, tx *store.Tx, p sdd.Principal, id sdd.SpecID, l sdd.Link, kind sdd.EventKind) error {
	entity := sdd.Ref{Type: sdd.NodeSpec, ID: int64(id)}
	if l.Task != nil {
		entity = *l.Task
	}
	return record(ctx, tx, p, id, entity, kind, map[string]string{"link": strconv.FormatInt(l.ID, 10), "kind": string(l.Kind), "url": l.URL})
}

// AddLink adds a typed link to a spec or task of a non-archived spec. A link is
// no part of what was approved, so the spec's status stays.
func (e *Engine) AddLink(ctx context.Context, p sdd.Principal, ref string, in sdd.LinkInput) (l sdd.Link, err error) {
	if err = e.allow(p, sdd.RoleWrite); err != nil {
		return l, err
	}
	if err = in.Validate(); err != nil {
		return l, err
	}
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, task, _, err := target(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		if err := writable(s); err != nil {
			return err
		}
		if l, err = tx.InsertLink(ctx, p.TenantID, s.ID, task, in, p.Subject); err != nil {
			return err
		}
		return linkEvent(ctx, tx, p, s.ID, l, sdd.EvLinkAdded)
	})
	return l, err
}

// ListLinks returns the links of a task, or of a spec and all its tasks, oldest
// first.
func (e *Engine) ListLinks(ctx context.Context, p sdd.Principal, ref string) (out []sdd.Link, err error) {
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
		s, task, _, err := target(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		out, err = tx.ListLinks(ctx, p.TenantID, s.ID, task)
		return err
	})
	return out, err
}

// RemoveLink removes a link of a non-archived spec.
func (e *Engine) RemoveLink(ctx context.Context, p sdd.Principal, id int64) error {
	return e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		l, err := tx.GetLink(ctx, p.TenantID, id)
		if err != nil {
			return err
		}
		s, err := tx.SpecByName(ctx, p.TenantID, l.Spec)
		if err != nil {
			return err
		}
		if err := writable(s); err != nil {
			return err
		}
		if err := tx.DeleteLink(ctx, p.TenantID, id); err != nil {
			return err
		}
		return linkEvent(ctx, tx, p, s.ID, l, sdd.EvLinkRemoved)
	})
}
