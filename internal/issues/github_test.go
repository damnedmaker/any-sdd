package issues_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-sdd/internal/issues"
)

const testToken = "placeholder-token"

// standIn is a server that records requests and answers with handle.
func standIn(t *testing.T, handle http.HandlerFunc) (url, tokenFile string, seen *[]string) {
	t.Helper()
	seen = &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			t.Errorf("authorization header missing on %s", r.URL.Path)
		}
		*seen = append(*seen, strings.TrimSpace(r.Method+" "+r.URL.EscapedPath()+" "+string(body)))
		handle(w, r)
	}))
	t.Cleanup(srv.Close)
	tokenFile = filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte(testToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return srv.URL, tokenFile, seen
}

func TestGitHubSetLabel(t *testing.T) {
	url, file, seen := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodDelete:
			w.WriteHeader(http.StatusNotFound) // already gone
		case http.MethodGet:
			_, _ = io.WriteString(w, `[{"name":"bug"}]`)
		}
	})
	g := &issues.GitHub{API: url, TokenFile: file}
	if err := g.SetLabel(t.Context(), "o/r", 7, issues.LabelDone, []string{issues.LabelInProgress}); err != nil {
		t.Fatal(err)
	}
	want := []string{"DELETE /repos/o/r/issues/7/labels/sdd:%20in%20progress", "GET /repos/o/r/issues/7/labels", `POST /repos/o/r/issues/7/labels {"labels":["sdd: done"]}`}
	if !slices.Equal(*seen, want) {
		t.Errorf("requests %q, want %q", *seen, want)
	}
}

// GitHub answers 404 for a label that is not there and for an issue the token
// may not touch, so only the list of labels tells that it is gone.
func TestGitHubRemoveNotFound(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		labels string
		ok     bool
	}{
		"gone":            {200, `[]`, true},
		"still there":     {200, `[{"name":"SDD: Done"}]`, false},
		"cannot be seen":  {404, ``, false},
		"issue deleted":   {410, ``, true},
		"answer not read": {200, `{`, false},
	} {
		url, file, _ := standIn(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.labels)
		})
		err := (&issues.GitHub{API: url, TokenFile: file}).SetLabel(t.Context(), "o/r", 1, "", []string{issues.LabelDone})
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestGitHubFailures(t *testing.T) {
	var elsewhere int
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere++ }))
	t.Cleanup(other.Close)
	for name, tc := range map[string]struct {
		status  int
		headers map[string]string
		body    string
		limited bool
	}{
		"server error":  {status: 500},
		"forbidden":     {status: 403},
		"redirect":      {status: 307, headers: map[string]string{"Location": other.URL}},
		"secondary":     {status: 403, body: `{"message":"You have exceeded a secondary rate limit."}`, limited: true},
		"too many":      {status: 429, headers: map[string]string{"Retry-After": "90"}, limited: true},
		"primary limit": {status: 403, headers: map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "4000000000"}, limited: true},
	} {
		url, file, _ := standIn(t, func(w http.ResponseWriter, _ *http.Request) {
			for k, v := range tc.headers {
				w.Header().Set(k, v)
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body+"you sent "+testToken)
		})
		err := (&issues.GitHub{API: url, TokenFile: file}).SetLabel(t.Context(), "o/r", 1, issues.LabelDone, nil)
		var limited *issues.RateLimited
		if err == nil || errors.As(err, &limited) != tc.limited || strings.Contains(err.Error(), testToken) {
			t.Errorf("%s: %v", name, err)
		}
		if tc.limited && !limited.Until.After(time.Now()) {
			t.Errorf("%s: until %v", name, limited.Until)
		}
	}
	if elsewhere != 0 {
		t.Error("a redirect was followed")
	}
}

func TestBadTokenFileIsNotQuoted(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("placeholder two-words"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := (&issues.GitHub{API: "http://127.0.0.1:1", TokenFile: file}).SetLabel(t.Context(), "o/r", 1, issues.LabelDone, nil)
	if err == nil || strings.Contains(err.Error(), "placeholder") {
		t.Errorf("err %v", err)
	}
}

func TestGitHubIssueURL(t *testing.T) {
	g := &issues.GitHub{}
	if repo, n, ok := g.Issue("/o/r.x/issues/12"); !ok || repo != "o/r.x" || n != 12 {
		t.Errorf("%q %d %v", repo, n, ok)
	}
	for _, path := range []string{"/o/r/pull/1", "/o/../issues/1", "/o/r%2Fx/issues/1", "/o/r/issues/0", "/o/r/issues/1/x", "/o/r/x/issues/1", "//o/r/issues/1"} {
		if _, _, ok := g.Issue(path); ok {
			t.Errorf("%s accepted", path)
		}
	}
}
