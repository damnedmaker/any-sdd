package engine

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/damnedmaker/any-sdd/internal/sdd"
	"github.com/damnedmaker/any-sdd/internal/store"
)

// specLink is the page of spec name of tenant t for approval errors:
// notify.spec_url with {spec} and {tenant} replaced, else server.public_url +
// /specs/<name>, else "" (no link).
func (e *Engine) specLink(t sdd.TenantID, name string) string {
	n := url.PathEscape(name)
	if tpl := e.cfg.Notify.SpecURL; tpl != "" {
		return strings.NewReplacer("{spec}", n, "{tenant}", string(t)).Replace(tpl)
	}
	if u := e.publicURL(); u != "" {
		return sdd.WithTenant(u+"/specs/"+n, e.LinkTenant(t))
	}
	return ""
}

// decisionLink is the place of decision id of spec name: the notify.spec_url
// page with #decision-<id>, else the approvals page of the web UI, which renders
// the decision anchors, relative when no public URL is configured either.
func (e *Engine) decisionLink(t sdd.TenantID, name string, id int64) string {
	var l string
	if e.cfg.Notify.SpecURL != "" {
		l = e.specLink(t, name)
	} else {
		l = sdd.WithTenant(e.publicURL()+"/specs/"+url.PathEscape(name)+"/approvals", e.LinkTenant(t))
	}
	return l + "#decision-" + strconv.FormatInt(id, 10)
}

// openDecisions counts the decisions that still need an answer (locked and
// retired ones do not).
func openDecisions(ds []sdd.Decision) int {
	n := 0
	for _, d := range ds {
		if d.Open() {
			n++
		}
	}
	return n
}

// openError refuses approval of spec s while decisions are open, naming each
// with its question (cut to 80 runes) and a link when one is configured.
func (e *Engine) openError(t sdd.TenantID, s sdd.Spec, ds []sdd.Decision) error {
	var parts []string
	for _, d := range ds {
		if !d.Open() {
			continue
		}
		q := []rune(d.Question)
		if len(q) > 80 {
			q = append(q[:80], '.', '.', '.')
		}
		part := fmt.Sprintf("decision %d %q", d.ID, string(q))
		if l := e.decisionLink(t, s.Name, d.ID); l != "" {
			part += " (" + l + ")"
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return nil
	}
	noun := "decisions"
	if len(parts) == 1 {
		noun = "decision"
	}
	return fmt.Errorf("%w: spec %s has %d open %s; answer them before approving: %s", sdd.ErrConflict, s.Name, len(parts), noun, strings.Join(parts, "; "))
}

// recordReady appends the ready event when a change of decision id took the
// open count of an approved or in_progress spec without an open to-do from
// before to zero. It runs in
// the deciding transaction under the spec lock, so a burst of answers yields
// one ready and the wake worker keeps no state of its own.
func recordReady(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec, id int64, before int, after []sdd.Decision) error {
	if (s.Status != sdd.SpecApproved && s.Status != sdd.SpecInProgress) || before == 0 || openDecisions(after) != 0 {
		return nil
	}
	if todos, err := tx.ListTodos(ctx, p.TenantID, s.ID, sdd.TodoOpen); err != nil || len(todos) > 0 {
		return err
	}
	return record(ctx, tx, p, s.ID, s.Ref(), sdd.EvDecision, map[string]string{"decision": strconv.FormatInt(id, 10), "op": sdd.OpReady})
}

// freeing runs change, which satisfies or removes a dependency on by, and
// records a ready event on each of specs that waited (approved or in_progress,
// open tasks, none workable) and has a workable task afterwards. The event
// names no agent: the agent that freed the spec is often the login subscribed
// to it, and its own writes would not wake it.
func freeing(ctx context.Context, tx *store.Tx, p sdd.Principal, by sdd.Ref, specs []sdd.SpecID, change func() error) error {
	// before the reads: two last dependencies finished at once would each see the other open
	if err := tx.LockSpecRanks(ctx, p.TenantID); err != nil {
		return err
	}
	var waiting []sdd.Spec
	for _, id := range specs {
		s, err := tx.SpecByID(ctx, p.TenantID, id)
		if err != nil {
			return err
		}
		if s.Status != sdd.SpecApproved && s.Status != sdd.SpecInProgress {
			continue
		}
		tr, err := loadTree(ctx, tx, p.TenantID, s)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(tr.tasks, openTask) && !workable(tr, true) {
			waiting = append(waiting, s)
		}
	}
	if err := change(); err != nil {
		return err
	}
	p.Agent, p.Session = "", ""
	for _, s := range waiting {
		tr, err := loadTree(ctx, tx, p.TenantID, s)
		if err != nil {
			return err
		}
		if !workable(tr, true) {
			continue
		}
		if err := event(ctx, tx, p, s, sdd.EvDecision, map[string]string{"op": sdd.OpReady, sdd.DetailUnblockedBy: by.String()}); err != nil {
			return err
		}
	}
	return nil
}

// dependents returns the specs other than own that depend on r, themselves or
// through a task.
func dependents(ctx context.Context, tx *store.Tx, t sdd.TenantID, r sdd.Ref, own sdd.SpecID) (out []sdd.SpecID, err error) {
	edges, err := tx.EdgesTouching(ctx, t, []sdd.Ref{r})
	if err != nil {
		return nil, err
	}
	for _, e := range edges {
		if e.Relation != sdd.RelDependsOn || e.To != r {
			continue
		}
		s, err := nodeSpec(ctx, tx, t, e.From)
		if err != nil {
			return nil, err
		}
		if s.ID != own && !slices.Contains(out, s.ID) {
			out = append(out, s.ID)
		}
	}
	return out, nil
}

// satisfying is freeing for a change that finishes r, a node of spec own.
func satisfying(ctx context.Context, tx *store.Tx, p sdd.Principal, r sdd.Ref, own sdd.SpecID, change func() error) error {
	// before the dependents are read, so no edge or finish slips in between
	if err := tx.LockSpecRanks(ctx, p.TenantID); err != nil {
		return err
	}
	specs, err := dependents(ctx, tx, p.TenantID, r, own)
	if err != nil {
		return err
	}
	return freeing(ctx, tx, p, r, specs, change)
}

// withPrevious marks a decision event detail changed when decision d, which
// had an answer before, now has a different choice or answer.
func withPrevious(m map[string]string, old, d sdd.Decision) map[string]string {
	if old.Chosen < 0 && old.Answer == "" || old.Chosen == d.Chosen && old.Answer == d.Answer {
		return m
	}
	m[sdd.DetailChanged] = "true"
	if old.Chosen >= 0 {
		m["previous"] = old.Options[old.Chosen]
	} else {
		m["previous"] = old.Answer
	}
	return m
}

// lockedSpec reads s again after the spec lock: under READ COMMITTED the status
// read before the lock may be stale, and recordReady must see the current one.
func lockedSpec(ctx context.Context, tx *store.Tx, t sdd.TenantID, s sdd.Spec) (sdd.Spec, error) {
	s, err := tx.SpecByID(ctx, t, s.ID)
	if err != nil {
		return s, err
	}
	return s, writable(s)
}
