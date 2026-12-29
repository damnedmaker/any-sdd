package engine

import (
	"context"
	"fmt"
	"slices"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

// sendBack moves s, read under the spec lock, back to review when it was
// approved before: what was approved (a plan or a build task) has changed. A
// spec in draft or review stays there.
func sendBack(ctx context.Context, tx *store.Tx, p sdd.Principal, s *sdd.Spec) error {
	if s.Status == sdd.SpecDraft || s.Status == sdd.SpecReview {
		return nil
	}
	if err := setStatus(ctx, tx, p, *s, sdd.SpecReview); err != nil {
		return err
	}
	s.Status = sdd.SpecReview
	return nil
}

// docChanged is sendBack for a new version of a kind that approval covers.
func docChanged(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec, kind sdd.DocKind) error {
	if kind != sdd.DocPlan && kind != sdd.DocImplPlan {
		return nil
	}
	return sendBack(ctx, tx, p, &s)
}

// buildChange reports whether patch edits build task t (another title or body,
// or a research task made a build task), and whether it changes what was
// approved: an edit, or dropping or restoring the task.
func buildChange(t sdd.Task, patch sdd.TaskPatch) (edited, counts bool) {
	built := t.Builds()
	if patch.Labels != nil {
		t.Labels = *patch.Labels
	}
	if !t.Builds() {
		return false, false
	}
	edited = !built || textDiffers(t, patch)
	return edited, edited || patch.Status != nil && (*patch.Status == sdd.TaskDropped || t.Status == sdd.TaskDropped)
}

// startNow is sdd.TaskStartAllowed for a task that the same call added or
// changed; before is the status the spec had until then.
func startNow(s sdd.Spec, before sdd.SpecStatus, t sdd.Task) error {
	err := sdd.TaskStartAllowed(s, t)
	if err != nil && s.Status != before {
		return fmt.Errorf("%w: adding or changing task %q sends spec %s back to review, so it cannot start in the same call", sdd.ErrConflict, t.Title, s.Name)
	}
	return err
}

// lastApproval is the newest approve verdict of as (newest first), nil for none.
func lastApproval(as []sdd.Approval) *sdd.Approval {
	i := slices.IndexFunc(as, func(a sdd.Approval) bool { return a.Verdict == sdd.VerdictApprove })
	if i < 0 {
		return nil
	}
	return &as[i]
}

// changesSince lists what differs from the last approval of a spec that is
// back in draft or review: newer plans, and build tasks added, changed, dropped
// or restored since.
func changesSince(ctx context.Context, tx *store.Tx, tenant sdd.TenantID, v sdd.SpecView, as []sdd.Approval, tasks []sdd.Task) ([]string, error) {
	a := lastApproval(as)
	if a == nil || v.Spec.Status != sdd.SpecDraft && v.Spec.Status != sdd.SpecReview {
		return nil, nil
	}
	verdicts, err := tx.Events(ctx, tenant, store.EventQuery{SpecID: v.Spec.ID, Kind: sdd.EvApproval})
	if err != nil {
		return nil, err
	}
	var seq int64
	for _, ev := range verdicts {
		if ev.IsApproval() {
			seq = ev.Seq
		}
	}
	evs, err := tx.Events(ctx, tenant, store.EventQuery{SpecID: v.Spec.ID, After: seq})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range v.Docs {
		switch was := a.Versions[d.Kind]; {
		case d.Kind != sdd.DocPlan && d.Kind != sdd.DocImplPlan || d.Version == was:
		case was == 0:
			out = append(out, fmt.Sprintf("%s version %d, new", d.Kind, d.Version))
		default:
			out = append(out, fmt.Sprintf("%s version %d, approved version %d", d.Kind, d.Version, was))
		}
	}
	added, dropped, op := map[sdd.Ref]bool{}, string(sdd.TaskDropped), map[sdd.Ref]string{}
	for _, ev := range evs {
		switch {
		case ev.Kind == sdd.EvTaskCreated:
			added[ev.Entity] = true
		case ev.Kind == sdd.EvTaskStatus && ev.Detail["to"] == dropped:
			op[ev.Entity] = "dropped"
		case ev.Kind == sdd.EvTaskStatus && ev.Detail["from"] == dropped:
			op[ev.Entity] = "restored"
		case ev.Kind == sdd.EvTaskUpdated && ev.Detail[sdd.DetailChanged] != "" && op[ev.Entity] == "":
			op[ev.Entity] = "changed"
		}
	}
	for _, t := range tasks {
		o := op[t.Ref()]
		if added[t.Ref()] {
			if t.Status == sdd.TaskDropped {
				continue
			}
			o = "added"
		}
		if o != "" && t.Builds() {
			out = append(out, fmt.Sprintf("%s %s: %s", t.Ref(), o, t.Title))
		}
	}
	return out, nil
}
