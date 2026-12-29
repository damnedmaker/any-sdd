package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

// MoveReport describes a spec moved to another tenant and the rows of each
// table that went with it.
type MoveReport struct {
	ID     sdd.SpecID       `json:"id"`
	Name   string           `json:"name"`
	From   sdd.TenantID     `json:"from"`
	To     sdd.TenantID     `json:"to"`
	DryRun bool             `json:"dry_run"`
	Rows   map[string]int64 `json:"rows"`
}

var errDryRun = errors.New("dry run")

// AdminMoveSpec moves the spec ref of p's tenant with everything belonging to
// it to tenant to. A dry run does the same and rolls it back, so it refuses
// exactly what the move refuses. The move is an event in the new tenant: its
// fresh seq is after every push cursor, which the seqs of the moved events may
// not be, and it tells the push whose copies to delete.
func (e *Engine) AdminMoveSpec(ctx context.Context, p sdd.Principal, ref string, to sdd.TenantID, dryRun bool) (MoveReport, error) {
	if !p.Admin {
		return MoveReport{}, fmt.Errorf("%w: moving a spec to another tenant needs an admin principal", sdd.ErrForbidden)
	}
	if to == p.TenantID {
		return MoveReport{}, fmt.Errorf("%w: the spec is already in tenant %s", sdd.ErrInvalid, to)
	}
	if e.tenant != "" && e.st.Dialect() == "sqlite" {
		return MoveReport{}, fmt.Errorf("%w: the SQLite file of tenant %s holds no other tenant; run without --tenant on the shared database (tenancy.default_tenant names the tenant to move from)", sdd.ErrInvalid, e.tenant)
	}
	rep := MoveReport{From: p.TenantID, To: to, DryRun: dryRun}
	err := e.st.Tx(ctx, func(tx *store.Tx) error {
		if err := tx.LockTables(ctx); err != nil {
			return err
		}
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		rep.ID, rep.Name = s.ID, s.Name
		if rep.Rows, err = tx.MoveSpecTenant(ctx, p.TenantID, to, s); err != nil {
			return err
		}
		in := p
		in.TenantID = to
		if err := event(ctx, tx, in, s, sdd.EvSpecMoved, map[string]string{sdd.DetailFromTenant: string(p.TenantID)}); err != nil {
			return err
		}
		if dryRun {
			return errDryRun
		}
		return nil
	})
	if errors.Is(err, errDryRun) {
		err = nil
	}
	return rep, err
}
