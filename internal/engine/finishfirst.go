package engine

import (
	"context"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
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
		mine, err := tx.ListTasks(ctx, p.TenantID, store.TaskQuery{Assignee: me})
		if err != nil {
			return err
		}
		assigned := map[string]bool{}
		for _, t := range mine {
			assigned[t.Spec] = true
		}
		for _, s := range specs {
			if s.Name == started {
				continue
			}
			if !assigned[s.Name] {
				ok, err := startedTask(ctx, tx, p, s.ID)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
			tr, err := loadTree(ctx, tx, p.TenantID, s)
			if err != nil {
				return err
			}
			if workable(tr) {
				out = append(out, s.Name)
			}
		}
		return nil
	})
	return out, err
}

// startedTask reports whether p has moved a task of the spec to in_progress.
func startedTask(ctx context.Context, tx *store.Tx, p sdd.Principal, id sdd.SpecID) (bool, error) {
	evs, err := tx.Events(ctx, p.TenantID, store.EventQuery{SpecID: id, Kind: sdd.EvTaskStatus})
	if err != nil {
		return false, err
	}
	for _, e := range evs {
		if e.Detail["to"] == string(sdd.TaskInProgress) && e.Detail["agent"] == p.Agent && (p.Agent != "" || e.Actor == p.Subject) {
			return true, nil
		}
	}
	return false, nil
}

// workable reports whether a task of tr can be worked on now: neither finished
// nor a blocker, not waiting for a decision or a dependency (its own or the
// spec's), and not only waiting for its unfinished subtasks.
func workable(tr tree) bool {
	if len(tr.blocked[tr.spec.Ref()]) > 0 {
		return false
	}
	open := func(t sdd.Task) bool { return !sdd.Satisfied(sdd.NodeTask, string(t.Status)) }
	unfinished := map[sdd.Ref]bool{}
	for _, t := range tr.tasks {
		unfinished[t.Ref()] = open(t)
	}
	parents := map[sdd.Ref]bool{}
	for _, e := range tr.edges {
		if e.Relation == sdd.RelPartOf && unfinished[e.From] {
			parents[e.To] = true
		}
	}
	for _, t := range tr.tasks {
		r := t.Ref()
		if open(t) && t.Kind != sdd.KindBlocker && !t.Blocked && len(tr.blocked[r]) == 0 && !parents[r] {
			return true
		}
	}
	return false
}
