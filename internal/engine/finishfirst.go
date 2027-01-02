package engine

import (
	"context"
	"slices"
	"time"

	"github.com/damnedmaker/any-sdd/internal/sdd"
	"github.com/damnedmaker/any-sdd/internal/store"
)

// finishFirst lists, in rank order, the in_progress specs other than started
// that are p's, have a workable task and wait for no later date (UTC). A spec is
// p's when p started one of its tasks or is the assignee of one; an agent is
// known by its name only.
func (e *Engine) finishFirst(ctx context.Context, p sdd.Principal, started string) (out []sdd.FinishSpec, err error) {
	me := p.Agent
	if me == "" {
		me = p.Subject
	}
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
		specs, err := tx.ListSpecs(ctx, p.TenantID, sdd.SpecFilter{Status: sdd.SpecInProgress})
		if err != nil {
			return err
		}
		today := e.now().UTC().Format(time.DateOnly)
		for _, s := range specs {
			if s.Name == started || s.WaitingDate > today {
				continue
			}
			tr, err := loadTree(ctx, tx, p.TenantID, s)
			if err != nil {
				return err
			}
			free := workableTasks(tr)
			if len(free) == 0 {
				continue
			}
			mine := slices.ContainsFunc(tr.tasks, func(t sdd.Task) bool { return t.Assignee == me })
			if !mine {
				if mine, err = tx.StartedTask(ctx, p.TenantID, s.ID, p); err != nil {
					return err
				}
			}
			if !mine {
				continue
			}
			f := sdd.FinishSpec{ID: s.ID, Name: s.Name}
			if s.WaitingDate == "" {
				f.Waiting = s.Waiting
			}
			for _, t := range free {
				f.Tasks = append(f.Tasks, sdd.FinishTask{ID: t.ID, Title: t.Title, Status: t.Status})
			}
			out = append(out, f)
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

// workable reports whether any task of tr can be worked on now.
func workable(tr tree) bool { return len(workableTasks(tr)) > 0 }

// workableTasks returns the tasks of tr that can be worked on now: not finished,
// not waiting for a decision or a dependency (its own or the spec's), and not
// only waiting for their unfinished subtasks.
func workableTasks(tr tree) (out []sdd.Task) {
	if len(tr.blocked[tr.spec.Ref()]) > 0 {
		return nil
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
		if openTask(t) && !t.Blocked && len(tr.blocked[r]) == 0 && !parents[r] {
			out = append(out, t)
		}
	}
	return out
}
