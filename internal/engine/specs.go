package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/damnedmaker/any-sdd/internal/sdd"
	"github.com/damnedmaker/any-sdd/internal/store"
)

// CreateSpec creates a draft spec.
func (e *Engine) CreateSpec(ctx context.Context, p sdd.Principal, in sdd.SpecInput) (s sdd.Spec, err error) {
	if err = e.allow(p, sdd.RoleWrite); err != nil {
		return s, err
	}
	if err = in.Validate(); err == nil {
		err = sdd.ValidWakeLabels(in.Labels)
	}
	if err != nil {
		return s, err
	}
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		if in.ExternalRef != "" {
			old, err := tx.SpecByExternalRef(ctx, p.TenantID, in.ExternalRef)
			if err == nil {
				s = old
				return nil
			}
			if !errors.Is(err, sdd.ErrNotFound) {
				return err
			}
		}
		if s, err = tx.InsertSpec(ctx, p.TenantID, in, p.Subject); err != nil {
			return err
		}
		return event(ctx, tx, p, s, sdd.EvSpecCreated, nil)
	})
	if err == nil {
		s.URL = e.pageURL(p.TenantID, s.Ref())
	}
	return s, err
}

// MoveSpec ranks spec directly before or after relativeTo and renumbers the
// ranks between them in one transaction. A move that changes nothing writes no
// event; moving a spec relative to itself is sdd.ErrInvalid, above a dependency or
// below a dependent of the same status sdd.ErrConflict.
func (e *Engine) MoveSpec(ctx context.Context, p sdd.Principal, ref, relativeTo string, before bool) (s sdd.Spec, err error) {
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		if err := tx.LockSpecRanks(ctx, p.TenantID); err != nil {
			return err
		}
		if s, err = spec(ctx, tx, p.TenantID, ref); err != nil {
			return err
		}
		rel, err := spec(ctx, tx, p.TenantID, relativeTo)
		if err != nil {
			return err
		}
		if rel.ID == s.ID {
			return fmt.Errorf("%w: spec %s cannot move relative to itself", sdd.ErrInvalid, s.Name)
		}
		from, to := s.Priority, rel.Priority
		switch {
		case from < to && before:
			to--
		case from > to && !before:
			to++
		}
		if to == from {
			return nil
		}
		if to < from {
			err = tx.ShiftSpecs(ctx, p.TenantID, to, from-1, 1)
		} else {
			err = tx.ShiftSpecs(ctx, p.TenantID, from+1, to, -1)
		}
		if err != nil {
			return err
		}
		if err := tx.SetSpecPriority(ctx, p.TenantID, s.ID, to); err != nil {
			return err
		}
		position := "after"
		if before {
			position = "before"
		}
		s.Priority = to
		if err := checkOrder(ctx, tx, p.TenantID, s); err != nil {
			return err
		}
		return event(ctx, tx, p, s, sdd.EvSpecMoved, map[string]string{
			"from": strconv.Itoa(from), "to": strconv.Itoa(to), "relative_to": rel.Name, "position": position,
		})
	})
	if err == nil {
		s.URL = e.pageURL(p.TenantID, s.Ref())
	}
	return s, err
}

// ListSpecs lists the tenant's specs matching f, each with its leaf progress
// and whether it is blocked.
func (e *Engine) ListSpecs(ctx context.Context, p sdd.Principal, f sdd.SpecFilter) (out []sdd.Spec, err error) {
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
		if out, err = tx.ListSpecs(ctx, p.TenantID, f); err != nil || len(out) == 0 {
			return err
		}
		return withProgress(ctx, tx, p.TenantID, out)
	})
	return out, err
}

// markOpen sets what of s is open from tasks, those of s, ds, those of s or of
// the whole tenant, and todos, the open ones of the same; all in id order.
func markOpen(s *sdd.Spec, ds []sdd.Decision, todos []sdd.Todo, tasks []sdd.Task) {
	for _, d := range ds {
		if d.Spec == s.Name && d.Open() {
			if len(s.OpenDecisions) == 0 {
				s.OpenQuestion = d.Question
			}
			s.OpenDecisions = append(s.OpenDecisions, d.ID)
		}
	}
	for _, d := range todos {
		if d.Spec == s.Name {
			s.OpenTodos = append(s.OpenTodos, sdd.SpecTodo{ID: d.ID, Title: d.Title})
		}
	}
	for _, t := range tasks {
		if t.Kind == sdd.KindBlocker && t.Status != sdd.TaskDone && t.Status != sdd.TaskDropped {
			s.OpenBlockers = append(s.OpenBlockers, t.ID)
		}
	}
}

// withProgress sets Progress, Blocked, BlockedBy and the open decisions and
// blockers on each spec, from the tenant's tasks, edges and decisions loaded once
// instead of one tree per spec.
func withProgress(ctx context.Context, tx *store.Tx, tenant sdd.TenantID, specs []sdd.Spec) error {
	tasks, err := tx.ListTasks(ctx, tenant, store.TaskQuery{})
	if err != nil {
		return err
	}
	partOf, err := tx.EdgesOf(ctx, tenant, sdd.RelPartOf)
	if err != nil {
		return err
	}
	dependsOn, err := tx.EdgesOf(ctx, tenant, sdd.RelDependsOn)
	if err != nil {
		return err
	}
	targets := make([]sdd.Ref, len(dependsOn))
	for i, e := range dependsOn {
		targets[i] = e.To
	}
	status, err := tx.Statuses(ctx, tenant, targets)
	if err != nil {
		return err
	}
	blocked := sdd.BlockedBy(dependsOn, status)
	ds, err := tenantDecisions(ctx, tx, tenant)
	if err != nil {
		return err
	}
	todos, err := tx.ListTodos(ctx, tenant, 0, sdd.TodoOpen)
	if err != nil {
		return err
	}
	markBlocked(tasks, ds, todos)
	tasksOf, edgesOf, specOf := map[string][]sdd.Task{}, map[string][]sdd.Edge{}, map[int64]string{}
	for _, t := range tasks {
		tasksOf[t.Spec] = append(tasksOf[t.Spec], t)
		specOf[int64(t.ID)] = t.Spec
	}
	for _, e := range partOf {
		if e.From.Type == sdd.NodeTask {
			edgesOf[specOf[e.From.ID]] = append(edgesOf[specOf[e.From.ID]], e)
		}
	}
	decisionsBySpec := map[string][]sdd.Decision{}
	for _, d := range ds {
		decisionsBySpec[d.Spec] = append(decisionsBySpec[d.Spec], d)
	}
	for i, s := range specs {
		specs[i].LOC = estimate(s.BaseLOC, decisionsBySpec[s.Name])
		pr, _ := sdd.Rollup(tasksOf[s.Name], edgesOf[s.Name], blocked)
		specs[i].Progress = &pr
		specs[i].Blocked = len(blocked[s.Ref()]) > 0
		specs[i].BlockedBy = blocked[s.Ref()]
		markOpen(&specs[i], ds, todos, tasksOf[s.Name])
	}
	return nil
}

// GetSpec returns the spec with its latest documents, approval, leaf progress
// and the unsatisfied depends_on targets of the spec.
func (e *Engine) GetSpec(ctx context.Context, p sdd.Principal, ref string) (v sdd.SpecView, err error) {
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
		if v.Spec, err = spec(ctx, tx, p.TenantID, ref); err != nil {
			return err
		}
		if v.Docs, err = tx.LatestDocs(ctx, p.TenantID, v.Spec.ID); err != nil {
			return err
		}
		if v.Trees, err = tx.CardKeys(ctx, p.TenantID, v.Spec.ID); err != nil {
			return err
		}
		tr, err := loadTree(ctx, tx, p.TenantID, v.Spec)
		if err != nil {
			return err
		}
		v.Progress, _ = sdd.Rollup(tr.tasks, tr.edges, tr.blocked)
		v.BlockedBy = tr.blocked[v.Spec.Ref()]
		markOpen(&v.Spec, tr.decisions, tr.todos, tr.tasks)
		v.Spec.LOC = estimate(v.Spec.BaseLOC, tr.decisions)
		as, err := tx.ListApprovals(ctx, p.TenantID, v.Spec.ID)
		if err != nil {
			return err
		}
		if len(as) > 0 {
			v.Approval = &as[0]
		}
		if v.AnswersFrozen, err = wasApproved(ctx, tx, p.TenantID, v.Spec); err != nil {
			return err
		}
		v.Changes, err = changesSince(ctx, tx, p.TenantID, v, as, tr.tasks)
		return err
	})
	if err == nil {
		v.Spec.URL = e.pageURL(p.TenantID, v.Spec.Ref())
	}
	return v, err
}

// UpdateSpec sets title and labels, then moves the status through a manual
// transition guarded on the current status.
func (e *Engine) UpdateSpec(ctx context.Context, p sdd.Principal, ref string, patch sdd.SpecPatch) (s sdd.Spec, err error) {
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		if to := patch.Status; to != nil && (*to == sdd.SpecInProgress || sdd.Satisfied(sdd.NodeSpec, string(*to))) {
			// before the status is read and any row is written, see checkStart
			if err := tx.LockSpecRanks(ctx, p.TenantID); err != nil {
				return err
			}
		}
		if s, err = spec(ctx, tx, p.TenantID, ref); err != nil {
			return err
		}
		if patch.Title != nil || patch.Labels != nil || patch.BaseLOC != nil || patch.Waiting != nil || patch.WaitingDate != nil {
			in := sdd.SpecInput{Name: s.Name, Title: s.Title, Labels: s.Labels, BaseLOC: patch.BaseLOC}
			if patch.Title != nil {
				in.Title = *patch.Title
			}
			if patch.Labels != nil {
				in.Labels = *patch.Labels
				if err := sdd.ValidWakeLabels(in.Labels); err != nil {
					return err
				}
			}
			if err := in.Validate(); err != nil {
				return err
			}
			if err := tx.UpdateSpecFields(ctx, p.TenantID, s.ID, patch.Title, patch.Labels, patch.BaseLOC); err != nil {
				return err
			}
			if patch.Waiting != nil || patch.WaitingDate != nil {
				if err := setWaiting(ctx, tx, p.TenantID, s, patch); err != nil {
					return err
				}
			}
			if err := event(ctx, tx, p, s, sdd.EvSpecUpdated, nil); err != nil {
				return err
			}
		}
		if patch.Status != nil {
			if err := sdd.SpecTransition(s.Status, *patch.Status); err != nil {
				return err
			}
			if *patch.Status == sdd.SpecReview {
				if err := publishChanged(ctx, tx, p, s); err != nil {
					return err
				}
			}
			if err := setStatus(ctx, tx, p, s, *patch.Status); err != nil {
				return err
			}
		}
		if s, err = tx.SpecByID(ctx, p.TenantID, s.ID); err != nil {
			return err
		}
		if patch.Status != nil && *patch.Status == sdd.SpecReview {
			return e.subscribeWakeAgent(ctx, tx, p, s, false)
		}
		return nil
	})
	if err == nil {
		s.URL = e.pageURL(p.TenantID, s.Ref())
	}
	return s, err
}

// publishChanged publishes every non-empty card tree of s whose compiled body
// differs from the latest version of its document; an error names the tree.
func publishChanged(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec) error {
	keys, err := tx.CardKeys(ctx, p.TenantID, s.ID)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if _, _, err := publish(ctx, tx, p, s, k, nil, "auto publish on review", true); err != nil {
			return fmt.Errorf("publish the %s tree: %w", treeName(k), err)
		}
	}
	return nil
}

// setStatus moves s from its read status to to and records spec_status; a
// lost guarded update or an unfinished dependency is sdd.ErrConflict.
func setStatus(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec, to sdd.SpecStatus) error {
	if err := checkStart(ctx, tx, p.TenantID, s, to); err != nil {
		return err
	}
	if to == sdd.SpecDone {
		if err := checkClosed(ctx, tx, p.TenantID, s); err != nil {
			return err
		}
	}
	move := func() error {
		ok, err := tx.SetSpecStatus(ctx, p.TenantID, s.ID, s.Status, to)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: spec %s is no longer %s", sdd.ErrConflict, s.Name, s.Status)
		}
		return event(ctx, tx, p, s, sdd.EvSpecStatus, map[string]string{"from": string(s.Status), "to": string(to)})
	}
	if !sdd.Satisfied(sdd.NodeSpec, string(to)) {
		return move()
	}
	return satisfying(ctx, tx, p, s.Ref(), s.ID, move)
}

// checkClosed refuses a done spec while a to-do of it is open, or a task of it
// is neither done nor dropped, and names them. It locks the spec, as creating a task does,
// so none can slip in between this list and the status update.
func checkClosed(ctx context.Context, tx *store.Tx, tenant sdd.TenantID, s sdd.Spec) error {
	if err := tx.LockSpec(ctx, tenant, s.ID); err != nil {
		return err
	}
	todos, err := tx.ListTodos(ctx, tenant, s.ID, sdd.TodoOpen)
	if err != nil {
		return err
	}
	if len(todos) > 0 {
		ids := make([]string, len(todos))
		for i, d := range todos {
			ids[i] = fmt.Sprintf("to-do %d", d.ID)
		}
		return fmt.Errorf("%w: %s cannot be done with open to-dos: %s; a person ticks them, or withdraw them with a reason",
			sdd.ErrConflict, s.Ref(), strings.Join(ids, ", "))
	}
	tasks, err := tx.ListTasks(ctx, tenant, store.TaskQuery{SpecID: s.ID})
	if err != nil {
		return err
	}
	var open []string
	for _, t := range tasks {
		if t.Status != sdd.TaskDone && t.Status != sdd.TaskDropped {
			open = append(open, fmt.Sprintf("%s (%s)", t.Ref(), t.Status))
		}
	}
	if len(open) > 0 {
		return fmt.Errorf("%w: %s cannot be done with open tasks: %s; finish or drop them first (dropping a build task sends the spec back to review, which needs a new approval)",
			sdd.ErrConflict, s.Ref(), strings.Join(open, ", "))
	}
	return nil
}

// agentOwns refuses an agent principal that has started no task of s. It does
// not bind an agent that passes agentMayApprove.
func agentOwns(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec) error {
	if p.Agent == "" {
		return nil
	}
	ok, err := tx.StartedTask(ctx, p.TenantID, s.ID, p)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: an agent decides only a spec it started a task of", sdd.ErrForbidden)
	}
	return nil
}

// agentMayApprove refuses an agent whose login is not in
// auth.agent_approval_group; no role, admin included, stands in for the group.
func (e *Engine) agentMayApprove(p sdd.Principal) error {
	group := e.cfg.Auth.AgentApprovalGroup
	if p.Agent == "" || group != "" && slices.Contains(p.Groups, group) {
		return nil
	}
	return sdd.ErrAgentApproval
}

// Approve decides on a spec in review: approve moves it to approved, reject
// back to draft. The approval snapshots the latest document versions.
func (e *Engine) Approve(ctx context.Context, p sdd.Principal, ref string, in sdd.ApprovalInput) (a sdd.Approval, err error) {
	if err = e.allow(p, sdd.RoleApprove); err != nil {
		return a, err
	}
	var to sdd.SpecStatus
	switch in.Verdict {
	case sdd.VerdictApprove:
		to = sdd.SpecApproved
	case sdd.VerdictReject:
		to = sdd.SpecDraft
	}
	if to == "" || utf8.RuneCountInString(in.Note) > 500 {
		return a, fmt.Errorf("%w: verdict must be approve or reject and the note at most 500 characters", sdd.ErrInvalid)
	}
	err = e.write(ctx, p, sdd.RoleApprove, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		if !p.Web && slices.Contains(e.cfg.Auth.WebOnlyApproval, string(p.TenantID)) {
			page := e.publicURL() + "/specs/" + url.PathEscape(s.Name) + "/approvals"
			return fmt.Errorf("%w: %s", sdd.ErrWebApproval, sdd.WithTenant(page, e.LinkTenant(p.TenantID)))
		}
		// after the web-only check, so that every caller it refuses gets the link
		if err := e.agentMayApprove(p); err != nil {
			return err
		}
		if s.Status != sdd.SpecReview {
			return fmt.Errorf("%w: spec %s is %s, not review", sdd.ErrConflict, s.Name, s.Status)
		}
		if to == sdd.SpecApproved {
			// under the spec lock, so an answer cannot slip in between
			if err := tx.LockSpec(ctx, p.TenantID, s.ID); err != nil {
				return err
			}
			ds, err := decisionsOf(ctx, tx, p.TenantID, s)
			if err != nil {
				return err
			}
			if err := e.openError(p.TenantID, s, ds); err != nil {
				return err
			}
		}
		if to == sdd.SpecApproved {
			// before the events below, so the approval lands after the cursor
			if err := e.subscribeWakeAgent(ctx, tx, p, s, true); err != nil {
				return err
			}
		}
		if err := setStatus(ctx, tx, p, s, to); err != nil {
			return err
		}
		docs, err := tx.LatestDocs(ctx, p.TenantID, s.ID)
		if err != nil {
			return err
		}
		versions := map[sdd.DocKind]int{}
		for _, d := range docs {
			versions[d.Kind] = max(versions[d.Kind], d.Version)
		}
		a, err = tx.InsertApproval(ctx, p.TenantID, s.ID, sdd.Approval{Verdict: in.Verdict, Note: in.Note, By: p.Subject, ByName: p.Who(), Versions: versions})
		if err != nil {
			return err
		}
		vs, err := json.Marshal(versions)
		if err != nil {
			return err
		}
		return event(ctx, tx, p, s, sdd.EvApproval, map[string]string{"verdict": string(in.Verdict), "versions": string(vs)})
	})
	return a, err
}

// ListApprovals lists the spec's decisions, newest first.
func (e *Engine) ListApprovals(ctx context.Context, p sdd.Principal, ref string) (out []sdd.Approval, err error) {
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		out, err = tx.ListApprovals(ctx, p.TenantID, s.ID)
		return err
	})
	return out, err
}
