package engine

import (
	"context"
	"slices"

	"github.com/damnedmaker/any-sdd/internal/sdd"
	"github.com/damnedmaker/any-sdd/internal/store"
)

// finishFirst names the in_progress specs other than started that are p's and
// still have a workable task, in rank order. A spec is p's when p started one of
// its tasks or is the assignee of one; an agent is known by its name only.
func (e *Engine) finishFirst(ctx context.Context, p sdd.Principal, started string) (out []string, err error) {
	me := p.Agent
	if me == "" {
		me = p.Subject
	}
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
		specs, err := tx.ListSpecs(ctx, p.TenantID, sdd.SpecFilter{Status: sdd.SpecInProgress})
		if err != nil {
			return err
		}
		for _, s := range specs {
			if s.Name == started {
				continue
			}
			tr, err := loadTree(ctx, tx, p.TenantID, s)
			if err != nil {
				return err
			}
			if !workable(tr, false) {
				continue
			}
			mine := slices.ContainsFunc(tr.tasks, func(t sdd.Task) bool { return t.Assignee == me })
			if !mine {
				if mine, err = tx.StartedTask(ctx, p.TenantID, s.ID, p); err != nil {
					return err
				}
			}
			if mine {
				out = append(out, s.Name)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// openTask reports whether t is neither done nor dropped.
func openTask(t sdd.Task) bool { return !sdd.Satisfied(sdd.NodeTask, string(t.Status)) }

// workable reports whether a task of tr can be worked on now: not finished, not
// waiting for a decision or a dependency (its own or the spec's), and not only
// waiting for its unfinished subtasks. A blocker task counts when blockers is set.
func workable(tr tree, blockers bool) bool {
	if len(tr.blocked[tr.spec.Ref()]) > 0 {
		return false
	}
	unfinished := map[sdd.Ref]bool{}
	for _, t := range tr.tasks {
		unfinished[t.Ref()] = openTask(t)
	}
	parents := map[sdd.Ref]bool{}
	for _, e := range tr.edges {
		if e.Relation == sdd.RelPartOf && unfinished[e.From] {
			parents[e.To] = true
		}
	}
	for _, t := range tr.tasks {
		r := t.Ref()
		if openTask(t) && (blockers || t.Kind != sdd.KindBlocker) && !t.Blocked && len(tr.blocked[r]) == 0 && !parents[r] {
			return true
		}
	}
	return false
}
