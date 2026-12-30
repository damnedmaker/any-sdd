package issues_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/issues"
)

func TestGitLabSetLabel(t *testing.T) {
	url, file, seen := standIn(t, func(http.ResponseWriter, *http.Request) {})
	g := &issues.GitLab{URL: url, TokenFile: file}
	if err := g.SetLabel(t.Context(), "g/sub/p", 7, issues.LabelDone, []string{issues.LabelInProgress}); err != nil {
		t.Fatal(err)
	}
	want := []string{`PUT /api/v4/projects/g%2Fsub%2Fp/issues/7 {"add_labels":"sdd: done","remove_labels":"sdd: in progress"}`}
	if !slices.Equal(*seen, want) {
		t.Errorf("requests %q, want %q", *seen, want)
	}
}

func TestGitLabFailures(t *testing.T) {
	var elsewhere int
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere++ }))
	t.Cleanup(other.Close)
	for name, tc := range map[string]struct {
		status  int
		headers map[string]string
		add     string
		ok      bool
		limited bool
	}{
		"server error":      {status: 500, add: issues.LabelDone},
		"redirect":          {status: 302, headers: map[string]string{"Location": other.URL}, add: issues.LabelDone},
		"missing on set":    {status: 404, add: issues.LabelDone},
		"missing on clear":  {status: 404}, // or no access: GitLab answers 200 for a label that is not there
		"deleted on clear":  {status: 410, ok: true},
		"too many requests": {status: 429, headers: map[string]string{"RateLimit-Reset": "4000000000"}, add: issues.LabelDone, limited: true},
	} {
		url, file, _ := standIn(t, func(w http.ResponseWriter, _ *http.Request) {
			for k, v := range tc.headers {
				w.Header().Set(k, v)
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, "you sent "+testToken)
		})
		err := (&issues.GitLab{URL: url, TokenFile: file}).SetLabel(t.Context(), "g/p", 1, tc.add, nil)
		var limited *issues.RateLimited
		if (err == nil) != tc.ok || errors.As(err, &limited) != tc.limited || err != nil && strings.Contains(err.Error(), testToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if elsewhere != 0 {
		t.Error("a redirect was followed")
	}
}

func TestGitLabIssueURL(t *testing.T) {
	g := &issues.GitLab{URL: "https://gitlab.example.com"}
	for _, path := range []string{"/g/sub/p/-/issues/12", "/g/sub/p/-/work_items/12"} {
		if repo, n, ok := g.Issue(path); !ok || repo != "g/sub/p" || n != 12 || g.Host() != "gitlab.example.com" {
			t.Errorf("%s: %q %d %v", path, repo, n, ok)
		}
	}
	for _, path := range []string{"/p/-/issues/1", "/g/p/issues/1", "/g/p/-/merge_requests/1", "/g/../-/issues/1", "/g%2Fx/p/-/issues/1", "/g/p/-/issues/1/x"} {
		if _, _, ok := g.Issue(path); ok {
			t.Errorf("%s accepted", path)
		}
	}
}
