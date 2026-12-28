package engine

import (
	"context"
	"fmt"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

func finished(s sdd.Spec) bool { return sdd.Satisfied(sdd.NodeSpec, string(s.Status)) }

// linkedSpecs returns the specs that s depends on and those that depend on s.
func linkedSpecs(ctx context.Context, tx *store.Tx, tenant sdd.TenantID, s sdd.Spec) (needs, neededBy []sdd.Spec, err error) {
	edges, err := tx.EdgesTouching(ctx, tenant, []sdd.Ref{s.Ref()})
	if err != nil {
		return nil, nil, err
	}
	for _, e := range edges {
		if e.Relation != sdd.RelDependsOn || e.From.Type != sdd.NodeSpec || e.To.Type != sdd.NodeSpec {
			continue
		}
		other, list := e.To, &needs
		if e.To == s.Ref() {
			other, list = e.From, &neededBy
		}
		o, err := tx.SpecByID(ctx, tenant, sdd.SpecID(other.ID))
		if err != nil {
			return nil, nil, err
		}
		*list = append(*list, o)
	}
	return needs, neededBy, nil
}

// orderError refuses dependent ranked above dep in the same unfinished status.
func orderError(dependent, dep sdd.Spec) error {
	if dependent.Status != dep.Status || finished(dep) || dependent.Priority > dep.Priority {
		return nil
	}
	return fmt.Errorf("%w: %s depends on %s, so it must be ranked below it", sdd.ErrConflict, dependent.Ref(), dep.Ref())
}

// checkOrder checks the rank of s against its own dependencies and dependents
// only, so a contradiction between other specs never stops the move that fixes it.
func checkOrder(ctx context.Context, tx *store.Tx, tenant sdd.TenantID, s sdd.Spec) error {
	needs, neededBy, err := linkedSpecs(ctx, tx, tenant, s)
	if err != nil {
		return err
	}
	for _, o := range needs {
		if err := orderError(s, o); err != nil {
			return err
		}
	}
	for _, o := range neededBy {
		if err := orderError(o, s); err != nil {
			return err
		}
	}
	return nil
}

// checkStart refuses moving s to in_progress or done while a spec it depends on
// is unfinished. The caller holds LockSpecRanks since before it read the status
// of s: a concurrent AddEdge would else miss the start, and the start the edge.
// Lock order is rank lock, then the edge lock of InsertEdge.
func checkStart(ctx context.Context, tx *store.Tx, tenant sdd.TenantID, s sdd.Spec, to sdd.SpecStatus) error {
	if to != sdd.SpecInProgress && to != sdd.SpecDone {
		return nil
	}
	needs, _, err := linkedSpecs(ctx, tx, tenant, s)
	if err != nil {
		return err
	}
	for _, o := range needs {
		if !finished(o) {
			return fmt.Errorf("%w: %s depends on %s, which is %s; finish it before %s goes to %s",
				sdd.ErrConflict, s.Ref(), o.Ref(), o.Status, s.Ref(), to)
		}
	}
	return nil
}
