package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func (*editService) Graph(context.Context, sdd.Principal, string) (sdd.Graph, error) {
	return sdd.Graph{}, nil
}

func (*fakeService) Graph(context.Context, sdd.Principal, string) (sdd.Graph, error) {
	return sdd.Graph{}, nil
}

func (*docService) Graph(context.Context, sdd.Principal, string) (sdd.Graph, error) {
	return sdd.Graph{}, nil
}

// linkService serves spec alpha (S-1), which depends on S-9 and is needed by S-4.
type linkService struct {
	*decisionService
	edge    sdd.Edge
	removed bool
	err     error
}

func (*linkService) Graph(context.Context, sdd.Principal, string) (sdd.Graph, error) {
	s := func(id int64) sdd.Ref { return sdd.Ref{Type: sdd.NodeSpec, ID: id} }
	return sdd.Graph{Spec: "alpha", Nodes: []sdd.Node{
		{Ref: s(1), Title: "A", Status: "draft"},
		{Ref: s(9), Title: "Base", Status: "done", External: true},
		{Ref: s(4), Title: "User", Status: "review", External: true},
	}, Edges: []sdd.Edge{{From: s(1), Relation: sdd.RelDependsOn, To: s(9)}, {From: s(4), Relation: sdd.RelDependsOn, To: s(1)}}}, nil
}

func (f *linkService) AddEdge(_ context.Context, _ sdd.Principal, e sdd.Edge) (sdd.Edge, error) {
	f.edge = e
	return e, f.err
}

func (f *linkService) RemoveEdge(_ context.Context, _ sdd.Principal, e sdd.Edge) error {
	f.edge, f.removed = e, true
	return f.err
}

func TestSpecPageShowsAndChangesDependencies(t *testing.T) {
	f := &linkService{decisionService: &decisionService{status: sdd.SpecDraft}}
	base := start(t, f, local())
	_, body := get(t, base+"/specs/alpha")
	_, deps, _ := strings.Cut(body, "<h2>Depends on</h2>")
	deps, users, ok := strings.Cut(deps, "<h2>Needed by</h2>")
	if !ok {
		t.Fatalf("no dependency panels:\n%s", body)
	}
	users, _, _ = strings.Cut(users, "</section>")
	wantAll(t, deps, `<a href="/specs/S-9">S-9</a> Base <span class="muted">done</span>`, `action="/edges/delete"`, `action="/edges"`,
		`name="from" value="S-1"`, `name="relation" value="depends_on"`, `name="back" value="/specs/alpha"`)
	wantAll(t, users, `<a href="/specs/S-4">S-4</a> User <span class="muted">review</span>`)
	if strings.Contains(users, "<form") {
		t.Errorf("needed by is not read only:\n%s", users)
	}

	form := func(to string) url.Values {
		return url.Values{"from": {"S-1"}, "relation": {"depends_on"}, "to": {to}, "back": {"/specs/alpha"}}
	}
	for path, removed := range map[string]bool{"/edges": false, "/edges/delete": true} {
		f.removed = false
		resp, _ := post(t, base+path, form("S-3"), "tok")
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha" || f.edge.To.ID != 3 || f.removed != removed {
			t.Errorf("%s = %d %q edge %+v removed %v", path, resp.StatusCode, resp.Header.Get("Location"), f.edge, f.removed)
		}
	}
	f.err = fmt.Errorf("%w: S-1 depends on S-3, so it must be ranked below it", sdd.ErrConflict)
	resp, body := post(t, base+"/edges", form("S-3"), "tok")
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("refused edge = %d, want 409", resp.StatusCode)
	}
	wantAll(t, body, `<p class="err">S-1 depends on S-3, so it must be ranked below it</p>`, "<h2>Depends on</h2>")

	f.err = sdd.NotFound("spec S-99")
	resp, body = post(t, base+"/edges", form("S-99"), "tok")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown dependency = %d, want 404", resp.StatusCode)
	}
	wantAll(t, body, `<p class="err">spec S-99 not found</p>`, "<h2>Depends on</h2>")
}

func TestRefusedTaskStartSaysWhy(t *testing.T) {
	f := &taskService{err: fmt.Errorf("%w: S-1 depends on S-9, which is draft", sdd.ErrConflict)}
	resp, body := postTask(t, start(t, f, local()), "/tasks/7/status", "tok", url.Values{"status": {"in_progress"}})
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("refused start = %d, want 409", resp.StatusCode)
	}
	wantAll(t, body, `<p class="err">S-1 depends on S-9, which is draft</p>`, `action="/tasks/7/status"`)
}
