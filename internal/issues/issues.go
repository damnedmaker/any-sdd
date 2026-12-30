// Package issues keeps a label on the GitHub and GitLab issues that specs and
// tasks link to, one way: nothing is read back, nothing is commented or closed.
//
// Each pass compares the label every linked issue should carry with what the
// issue_updates table says was written, so a removed link, a moved spec or a
// missed pass is made up for by the next one. Writing a label twice does no harm.
package issues

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// The labels any-sdd writes; it removes no other.
const (
	LabelInProgress = "sdd: in progress"
	LabelDone       = "sdd: done"
	LabelDropped    = "sdd: dropped"
	LabelArchived   = "sdd: archived"
)

// rank decides between several links to one issue: the highest wins.
var rank = map[string]int{LabelDropped: 1, LabelArchived: 2, LabelDone: 3, LabelInProgress: 4}

// label is what outsiders see of a link; empty means no label (draft, review,
// approved, todo).
func label(l sdd.IssueLink) string {
	switch {
	case l.Task == sdd.TaskDone:
		return LabelDone
	case l.Task == sdd.TaskDropped:
		return LabelDropped
	case l.Spec == sdd.SpecArchived:
		return LabelArchived
	case l.Task == sdd.TaskInProgress || l.Task == sdd.TaskReview:
		return LabelInProgress
	case l.Task != "":
		return ""
	case l.Spec == sdd.SpecInProgress:
		return LabelInProgress
	case l.Spec == sdd.SpecDone:
		return LabelDone
	}
	return ""
}

// Site is one host that takes labels.
type Site interface {
	Host() string
	// Issue parses the escaped path of an issue URL on the host.
	Issue(path string) (repo string, number int, ok bool)
	// SetLabel puts add (when not empty) on the issue and takes remove off. A
	// label that is already there or already gone is no error.
	SetLabel(ctx context.Context, repo string, number int, add string, remove []string) error
}

// RateLimited is a Site refusing further requests until a time.
type RateLimited struct{ Until time.Time }

func (e *RateLimited) Error() string {
	return "rate limited until " + e.Until.UTC().Format(time.RFC3339)
}

// Store is the links and the update state; *engine.Engine implements it.
type Store interface {
	// LockIssues is false when another worker holds the lock.
	LockIssues(ctx context.Context) (unlock func(), ok bool, err error)
	IssueLinks(ctx context.Context, t sdd.TenantID) ([]sdd.IssueLink, error)
	IssueUpdates(ctx context.Context, t sdd.TenantID) ([]sdd.IssueUpdate, error)
	SaveIssueUpdate(ctx context.Context, t sdd.TenantID, u sdd.IssueUpdate) error
	DeleteIssueUpdate(ctx context.Context, t sdd.TenantID, issue string) error
}

// Updater writes the labels of the tenants that have issue updates on.
type Updater struct {
	Store        Store
	Sites        []Site
	Repositories []string // allow list of host/repository; no other is ever written to
	Log          *slog.Logger
	Now          func() time.Time // nil means time.Now
	Pause        time.Duration    // between two writes, as GitHub asks

	paused map[string]time.Time // host to the end of its rate limit
	wrote  bool                 // this pass has made a request
}

const (
	firstRetry = 30 * time.Second
	maxRetry   = time.Hour
)

// key names the issue a link points at; false for anything that is not an issue
// of a known site in an allowed repository. It is strict, so that no link can
// choose which server is called or which path on it.
func (u *Updater) key(raw string) (string, bool) {
	p, err := url.Parse(raw)
	if err != nil || p.Scheme != "https" || p.User != nil || p.RawQuery != "" || p.ForceQuery || p.Opaque != "" {
		return "", false
	}
	for _, s := range u.Sites {
		if !strings.EqualFold(p.Host, s.Host()) {
			continue
		}
		repo, n, ok := s.Issue(p.EscapedPath())
		if !ok {
			return "", false
		}
		k := strings.ToLower(s.Host()+"/"+repo) + "#" + strconv.Itoa(n)
		_, _, _, ok = u.target(k)
		return k, ok
	}
	return "", false
}

// target resolves a stored key, checking the allow list again: the list may
// have shrunk since the row was written.
func (u *Updater) target(key string) (Site, string, int, bool) {
	full, num, _ := strings.Cut(key, "#")
	n, err := strconv.Atoi(num)
	host, repo, _ := strings.Cut(full, "/")
	if err != nil || !slices.ContainsFunc(u.Repositories, func(r string) bool { return strings.EqualFold(r, full) }) {
		return nil, "", 0, false
	}
	for _, s := range u.Sites {
		if strings.EqualFold(host, s.Host()) {
			return s, repo, n, true
		}
	}
	return nil, "", 0, false
}

// state is what all tenants together say about one issue.
type state struct {
	want   string                           // the label the issue should carry
	linked []sdd.TenantID                   // tenants whose links put a label on it
	rows   map[sdd.TenantID]sdd.IssueUpdate // what each tenant says may be on it
}

// Pass brings the issues linked by tenants up to date. An issue carries one
// label, decided over all of them; a tenant not passed in is left as it is.
// Only one worker passes at a time. A failed write is retried by a later pass
// and does not stop this one. When the links or rows of one tenant cannot be
// read nothing is written, as that tenant may want any label kept.
func (u *Updater) Pass(ctx context.Context, tenants []sdd.TenantID) error {
	unlock, ok, err := u.Store.LockIssues(ctx)
	if err != nil || !ok {
		return err
	}
	defer unlock()
	all := map[string]*state{}
	at := func(k string) *state {
		if all[k] == nil {
			all[k] = &state{rows: map[sdd.TenantID]sdd.IssueUpdate{}}
		}
		return all[k]
	}
	for _, t := range tenants {
		links, err := u.Store.IssueLinks(ctx, t)
		if err != nil {
			return fmt.Errorf("tenant %s: %w", t, err)
		}
		rows, err := u.Store.IssueUpdates(ctx, t)
		if err != nil {
			return fmt.Errorf("tenant %s: %w", t, err)
		}
		for _, l := range links {
			k, ok := u.key(l.URL)
			lb := label(l)
			if !ok || lb == "" {
				continue
			}
			s := at(k)
			if rank[lb] > rank[s.want] {
				s.want = lb
			}
			if !slices.Contains(s.linked, t) {
				s.linked = append(s.linked, t)
			}
		}
		for _, r := range rows {
			at(r.Issue).rows[t] = r
		}
	}
	u.wrote = false
	for _, k := range slices.Sorted(maps.Keys(all)) {
		if err := u.issue(ctx, k, all[k]); err != nil {
			return err
		}
	}
	return nil
}

// issue writes the wanted label on one issue. The rows of the tenants linking
// it (of those that have one, when the label goes) are saved before the request
// with every label that may end up there, so a crash or a half done write is
// undone later. The returned error is one of the store.
func (u *Updater) issue(ctx context.Context, key string, s *state) error {
	owners := s.linked
	if s.want == "" {
		owners = slices.Sorted(maps.Keys(s.rows))
	}
	var remove []string
	var next time.Time
	attempts := 0
	for _, r := range s.rows {
		for _, l := range r.Labels {
			if l != s.want {
				remove = append(remove, l)
			}
		}
		attempts = max(attempts, r.Attempts)
		if r.NextAttempt.After(next) {
			next = r.NextAttempt
		}
	}
	slices.Sort(remove)
	remove = slices.Compact(remove)
	save := func(row sdd.IssueUpdate) error {
		for _, t := range owners {
			if err := u.Store.SaveIssueUpdate(ctx, t, row); err != nil {
				return err
			}
		}
		return nil
	}
	forget := func(keep []sdd.TenantID) error {
		for t := range s.rows {
			if !slices.Contains(keep, t) {
				if err := u.Store.DeleteIssueUpdate(ctx, t, key); err != nil {
					return err
				}
			}
		}
		return nil
	}
	settled := s.want != "" && len(remove) == 0 && !slices.ContainsFunc(owners, func(t sdd.TenantID) bool {
		r, ok := s.rows[t]
		return !ok || r.Attempts > 0 || len(r.Labels) == 0
	})
	if settled {
		return forget(owners)
	}
	site, repo, n, ok := u.target(key)
	now := time.Now
	if u.Now != nil {
		now = u.Now
	}
	if !ok || now().Before(next) || now().Before(u.paused[site.Host()]) {
		return nil
	}
	row := sdd.IssueUpdate{Issue: key, Labels: slices.Clone(remove), Attempts: attempts + 1}
	if s.want != "" {
		row.Labels = append(row.Labels, s.want)
	}
	if err := save(row); err != nil {
		return err
	}
	if err := forget(owners); err != nil { // their labels are in the owners' rows now
		return err
	}
	if u.wrote {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(u.Pause):
		}
	}
	u.wrote = true
	if err := site.SetLabel(ctx, repo, n, s.want, remove); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var limited *RateLimited
		if errors.As(err, &limited) {
			row.NextAttempt = now().Add(maxRetry) // a server may name any time
			if limited.Until.Before(row.NextAttempt) {
				row.NextAttempt = limited.Until
			}
			if u.paused == nil {
				u.paused = map[string]time.Time{}
			}
			u.paused[site.Host()] = row.NextAttempt
		} else {
			row.NextAttempt = now().Add(min(firstRetry<<min(row.Attempts-1, 10), maxRetry))
		}
		row.LastError = err.Error()
		u.log().Warn("issue update failed", "tenants", owners, "issue", key, "attempts", row.Attempts, "err", err)
		return save(row)
	}
	u.log().Info("issue updated", "tenants", owners, "issue", key, "label", s.want)
	if s.want == "" {
		for _, t := range owners {
			if err := u.Store.DeleteIssueUpdate(ctx, t, key); err != nil {
				return err
			}
		}
		return nil
	}
	row.Labels, row.Attempts = []string{s.want}, 0
	return save(row)
}

func (u *Updater) log() *slog.Logger {
	if u.Log == nil {
		return slog.Default()
	}
	return u.Log
}

// Run passes over the tenants tenants returns, then again after every, until
// ctx ends.
func (u *Updater) Run(ctx context.Context, tenants func() []sdd.TenantID, every time.Duration) error {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := u.Pass(ctx, tenants()); err != nil && ctx.Err() == nil {
			u.log().Warn("issue updates failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}
