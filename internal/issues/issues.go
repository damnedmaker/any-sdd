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

	"github.com/szymonrychu/any-sdd/internal/sdd"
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

	paused map[string]time.Time // host to the end of its rate limit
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

// Pass brings the issues of tenants up to date. A tenant not passed in is left
// as it is. A failed write is retried by a later pass and does not stop this one.
func (u *Updater) Pass(ctx context.Context, tenants []sdd.TenantID) error {
	want := map[sdd.TenantID]map[string]string{}
	elsewhere := map[string]bool{} // issues some tenant puts a label on
	var errs []error
	for _, t := range tenants {
		links, err := u.Store.IssueLinks(ctx, t)
		if err != nil {
			errs = append(errs, fmt.Errorf("tenant %s: %w", t, err))
			continue // without the links every label would look unwanted
		}
		want[t] = map[string]string{}
		for _, l := range links {
			k, ok := u.key(l.URL)
			if lb := label(l); ok && rank[lb] > rank[want[t][k]] {
				want[t][k], elsewhere[k] = lb, true
			}
		}
	}
	for _, t := range tenants {
		if want[t] == nil {
			continue
		}
		if err := u.tenant(ctx, t, want[t], elsewhere); err != nil {
			errs = append(errs, fmt.Errorf("tenant %s: %w", t, err))
		}
	}
	return errors.Join(errs...)
}

func (u *Updater) tenant(ctx context.Context, t sdd.TenantID, want map[string]string, elsewhere map[string]bool) error {
	list, err := u.Store.IssueUpdates(ctx, t)
	if err != nil {
		return err
	}
	rows := map[string]sdd.IssueUpdate{}
	for _, r := range list {
		rows[r.Issue] = r
	}
	keys := slices.Collect(maps.Keys(want))
	for k := range rows {
		if _, ok := want[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		row, known := rows[k]
		row.Issue = k
		if want[k] == "" && elsewhere[k] { // moved to another tenant: its label now
			if err := u.Store.DeleteIssueUpdate(ctx, t, k); err != nil {
				return err
			}
			continue
		}
		if err := u.issue(ctx, t, row, known, want[k]); err != nil {
			return err
		}
	}
	return nil
}

// issue writes want on one issue. The row is saved before the request with
// every label that may end up there, so a crash or a half done write is undone
// later. The returned error is one of the store.
func (u *Updater) issue(ctx context.Context, t sdd.TenantID, row sdd.IssueUpdate, known bool, want string) error {
	var labels []string
	if want != "" {
		labels = []string{want}
	}
	if known && row.Attempts == 0 && slices.Equal(row.Labels, labels) || !known && want == "" {
		return nil
	}
	site, repo, n, ok := u.target(row.Issue)
	now := time.Now
	if u.Now != nil {
		now = u.Now
	}
	if !ok || now().Before(row.NextAttempt) || now().Before(u.paused[site.Host()]) {
		return nil
	}
	remove := slices.DeleteFunc(slices.Clone(row.Labels), func(l string) bool { return l == want })
	row.Labels = append(slices.Clone(remove), labels...)
	row.Attempts++
	row.NextAttempt = time.Time{}
	if err := u.Store.SaveIssueUpdate(ctx, t, row); err != nil {
		return err
	}
	if err := site.SetLabel(ctx, repo, n, want, remove); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var limited *RateLimited
		if errors.As(err, &limited) {
			row.NextAttempt = limited.Until
			if u.paused == nil {
				u.paused = map[string]time.Time{}
			}
			u.paused[site.Host()] = limited.Until
		} else {
			row.NextAttempt = now().Add(min(firstRetry<<min(row.Attempts-1, 10), maxRetry))
		}
		row.LastError = err.Error()
		u.log().Warn("issue update failed", "tenant", t, "issue", row.Issue, "attempts", row.Attempts, "err", err)
		return u.Store.SaveIssueUpdate(ctx, t, row)
	}
	u.log().Info("issue updated", "tenant", t, "issue", row.Issue, "label", want)
	if want == "" {
		return u.Store.DeleteIssueUpdate(ctx, t, row.Issue)
	}
	row.Labels, row.Attempts, row.LastError = labels, 0, ""
	return u.Store.SaveIssueUpdate(ctx, t, row)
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
