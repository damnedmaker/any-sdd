package issues_test

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-sdd/internal/issues"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

type memStore struct {
	links map[sdd.TenantID][]sdd.IssueLink
	rows  map[sdd.TenantID]map[string]sdd.IssueUpdate
}

func (m *memStore) IssueLinks(_ context.Context, t sdd.TenantID) ([]sdd.IssueLink, error) {
	return m.links[t], nil
}

func (m *memStore) IssueUpdates(_ context.Context, t sdd.TenantID) (out []sdd.IssueUpdate, _ error) {
	for _, r := range m.rows[t] {
		out = append(out, r)
	}
	return out, nil
}

func (m *memStore) SaveIssueUpdate(_ context.Context, t sdd.TenantID, u sdd.IssueUpdate) error {
	if m.rows[t] == nil {
		m.rows[t] = map[string]sdd.IssueUpdate{}
	}
	m.rows[t][u.Issue] = u
	return nil
}

func (m *memStore) DeleteIssueUpdate(_ context.Context, t sdd.TenantID, issue string) error {
	delete(m.rows[t], issue)
	return nil
}

// fakeSite takes paths /<repo>/<n> and records what it is asked to write.
type fakeSite struct {
	calls []string
	err   error
}

func (f *fakeSite) Host() string { return "example.com" }

func (f *fakeSite) Issue(path string) (string, int, bool) {
	var n int
	repo, num, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	_, err := fmt.Sscan(num, &n)
	return repo, n, ok && err == nil
}

func (f *fakeSite) SetLabel(_ context.Context, repo string, n int, add string, remove []string) error {
	f.calls = append(f.calls, fmt.Sprintf("%s#%d +%s -%s", repo, n, add, strings.Join(remove, ",")))
	return f.err
}

type rig struct {
	store *memStore
	site  *fakeSite
	up    *issues.Updater
	now   time.Time
}

func newRig() *rig {
	r := &rig{store: &memStore{links: map[sdd.TenantID][]sdd.IssueLink{}, rows: map[sdd.TenantID]map[string]sdd.IssueUpdate{}}, site: &fakeSite{}, now: time.Unix(1000, 0)}
	r.up = &issues.Updater{Store: r.store, Sites: []issues.Site{r.site}, Repositories: []string{"example.com/repo"}, Now: func() time.Time { return r.now }}
	return r
}

func (r *rig) pass(t *testing.T, want ...string) {
	t.Helper()
	r.site.calls = nil
	if err := r.up.Pass(t.Context(), []sdd.TenantID{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.site.calls, want) {
		t.Fatalf("calls %q, want %q", r.site.calls, want)
	}
}

func link(spec sdd.SpecStatus, task sdd.TaskStatus) sdd.IssueLink {
	return sdd.IssueLink{URL: "https://example.com/Repo/1", Spec: spec, Task: task}
}

func TestLabelByState(t *testing.T) {
	for _, tc := range []struct {
		links []sdd.IssueLink
		want  string
	}{
		{[]sdd.IssueLink{link(sdd.SpecApproved, "")}, ""},
		{[]sdd.IssueLink{link(sdd.SpecInProgress, "")}, issues.LabelInProgress},
		{[]sdd.IssueLink{link(sdd.SpecDone, "")}, issues.LabelDone},
		{[]sdd.IssueLink{link(sdd.SpecArchived, "")}, issues.LabelArchived},
		{[]sdd.IssueLink{link(sdd.SpecInProgress, sdd.TaskTodo)}, ""},
		{[]sdd.IssueLink{link(sdd.SpecInProgress, sdd.TaskReview)}, issues.LabelInProgress},
		{[]sdd.IssueLink{link(sdd.SpecArchived, sdd.TaskDropped)}, issues.LabelDropped},
		{[]sdd.IssueLink{link(sdd.SpecDone, ""), link(sdd.SpecInProgress, sdd.TaskInProgress)}, issues.LabelInProgress},
	} {
		r := newRig()
		r.store.links["a"] = tc.links
		var want []string
		if tc.want != "" {
			want = []string{"repo#1 +" + tc.want + " -"}
		}
		r.pass(t, want...)
		r.pass(t) // once is enough
	}
}

func TestChangeAndRemovedLinkTakeTheLabelOff(t *testing.T) {
	r := newRig()
	r.store.links["a"] = []sdd.IssueLink{link(sdd.SpecInProgress, "")}
	r.pass(t, "repo#1 +sdd: in progress -")
	r.store.links["a"] = []sdd.IssueLink{link(sdd.SpecDone, "")}
	r.pass(t, "repo#1 +sdd: done -sdd: in progress")
	r.store.links["a"] = nil
	r.pass(t, "repo#1 + -sdd: done")
	r.pass(t)
}

func TestMovedToAnotherTenantKeepsTheLabel(t *testing.T) {
	r := newRig()
	r.store.links["a"] = []sdd.IssueLink{link(sdd.SpecDone, "")}
	r.pass(t, "repo#1 +sdd: done -")
	r.store.links["a"], r.store.links["b"] = nil, r.store.links["a"]
	r.pass(t, "repo#1 +sdd: done -")
	r.pass(t)
}

func TestRefusedURLs(t *testing.T) {
	for _, u := range []string{
		"http://example.com/repo/1", "https://evil.test/repo/1", "https://example.com:8443/repo/1",
		"https://user@example.com/repo/1", "https://example.com/repo/1?x=1", "https://example.com/other/1",
	} {
		r := newRig()
		r.store.links["a"] = []sdd.IssueLink{{URL: u, Spec: sdd.SpecDone}}
		r.pass(t)
	}
}

func TestRetryBacksOffAndKeepsWhatMayBeWritten(t *testing.T) {
	r := newRig()
	r.site.err = errors.New("status 500")
	r.store.links["a"] = []sdd.IssueLink{link(sdd.SpecInProgress, "")}
	r.pass(t, "repo#1 +sdd: in progress -")
	r.pass(t)
	w := httptest.NewRecorder()
	issues.Metrics(r.store, func() []sdd.TenantID { return []sdd.TenantID{"a"} }, nil)(w, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(w.Body.String(), `any_sdd_issue_updates_failing{tenant="a"} 1`) {
		t.Errorf("metrics %s", w.Body)
	}
	r.store.links["a"] = nil // removed before it was confirmed: still cleared
	r.site.err = nil
	r.now = r.now.Add(30 * time.Second)
	r.pass(t, "repo#1 + -sdd: in progress")
}

func TestRateLimitPausesTheHost(t *testing.T) {
	r := newRig()
	r.site.err = &issues.RateLimited{Until: r.now.Add(time.Hour)}
	r.store.links["a"] = []sdd.IssueLink{link(sdd.SpecDone, ""), {URL: "https://example.com/repo/2", Spec: sdd.SpecDone}}
	r.pass(t, "repo#1 +sdd: done -")
	r.now = r.now.Add(59 * time.Minute)
	r.pass(t)
	r.now = r.now.Add(time.Minute)
	r.site.err = nil
	r.pass(t, "repo#1 +sdd: done -", "repo#2 +sdd: done -")
}
