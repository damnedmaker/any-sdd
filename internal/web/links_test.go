package web_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

type proofService struct {
	specViewService
	target  string
	added   sdd.LinkInput
	removed int64
}

func (*proofService) ListSubscriptions(context.Context, sdd.Principal, string) ([]sdd.Subscription, error) {
	return nil, nil
}

func (*proofService) ListLinks(context.Context, sdd.Principal, string) ([]sdd.Link, error) {
	return []sdd.Link{{ID: 3, Spec: "alpha", Task: &sdd.Ref{Type: sdd.NodeTask, ID: 2}, Kind: sdd.LinkPullRequest,
		URL: "https://example.com/pull/1", CreatedBy: "bot"}}, nil
}

func (l *proofService) AddLink(_ context.Context, _ sdd.Principal, target string, in sdd.LinkInput) (sdd.Link, error) {
	l.target, l.added = target, in
	return sdd.Link{ID: 4, Spec: "alpha"}, nil
}

func (l *proofService) RemoveLink(_ context.Context, _ sdd.Principal, id int64) error {
	l.removed = id
	return nil
}

func TestSpecPageListsAddsAndRemovesLinks(t *testing.T) {
	svc := &proofService{}
	base := start(t, svc, local())
	_, body := get(t, base+"/specs/alpha")
	for _, want := range []string{`href="https://example.com/pull/1"`, "pull_request", "claimed by bot", `>T-2</a>`, `action="/links/3/delete"`, "<option>ci_run</option>"} {
		if !strings.Contains(body, want) {
			t.Errorf("spec page misses %q", want)
		}
	}
	form := url.Values{"target": {"alpha"}, "kind": {"release"}, "url": {" https://example.com/v1 "}}
	if resp, _ := post(t, base+"/links", form, "tok"); resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha" {
		t.Errorf("add: %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if svc.target != "alpha" || svc.added != (sdd.LinkInput{Kind: sdd.LinkRelease, URL: "https://example.com/v1"}) {
		t.Errorf("added %q %+v", svc.target, svc.added)
	}
	if resp, _ := post(t, base+"/links/3/delete", url.Values{"back": {"/specs/alpha"}}, "tok"); resp.StatusCode != http.StatusSeeOther || svc.removed != 3 {
		t.Errorf("remove: %d, removed %d", resp.StatusCode, svc.removed)
	}
}
