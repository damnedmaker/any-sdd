package web_test

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/api"
	"github.com/szymonrychu/any-sdd/internal/config"
	"github.com/szymonrychu/any-sdd/internal/engine"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

func TestApprovalPageListsChangesUntilTheNextApproval(t *testing.T) {
	me := sdd.Principal{Subject: "me", TenantID: "a", AllGroups: true}
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	title := "renamed"
	dropped, todo := sdd.TaskDropped, sdd.TaskTodo
	update := func(p sdd.TaskPatch) func(*testing.T, *engine.Engine, sdd.TaskID) {
		return func(t *testing.T, e *engine.Engine, id sdd.TaskID) {
			_, err := e.UpdateTask(t.Context(), me, id, p)
			must(t, err)
		}
	}
	putDoc := func(in sdd.DocInput) func(*testing.T, *engine.Engine, sdd.TaskID) {
		return func(t *testing.T, e *engine.Engine, _ sdd.TaskID) {
			_, err := e.PutDoc(t.Context(), me, "s", in)
			must(t, err)
		}
	}
	for _, c := range []struct {
		name   string
		before func(*testing.T, *engine.Engine, sdd.TaskID) // part of the first approval
		change func(*testing.T, *engine.Engine, sdd.TaskID)
		want   string
	}{
		{"new document version", nil, putDoc(sdd.DocInput{Kind: sdd.DocPlan, Body: "# Plan\n\nmore"}), "plan version 2, approved version 1"},
		{"new document", nil, putDoc(sdd.DocInput{Kind: sdd.DocImplPlan, Body: "# Impl", ImplPlan: &sdd.ImplPlan{Goal: "g"}}), "impl_plan version 1, new"},
		{"task added", nil, func(t *testing.T, e *engine.Engine, _ sdd.TaskID) {
			_, err := e.CreateTask(t.Context(), me, sdd.TaskInput{Spec: "s", Title: "more"})
			must(t, err)
		}, "T-2 added: more"},
		{"task changed", nil, update(sdd.TaskPatch{Title: &title}), "T-1 changed: renamed"},
		{"task deleted", nil, update(sdd.TaskPatch{Status: &dropped}), "T-1 dropped: build"},
		{"task restored", update(sdd.TaskPatch{Status: &dropped}), update(sdd.TaskPatch{Status: &todo}), "T-1 restored: build"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := t.Context()
			cfg := config.Default()
			cfg.Database = config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "sdd.db")}
			e, err := engine.New(ctx, &cfg, "")
			must(t, err)
			t.Cleanup(func() { _ = e.Close() })
			_, err = e.CreateSpec(ctx, me, sdd.SpecInput{Name: "s", Title: "T"})
			must(t, err)
			putDoc(sdd.DocInput{Kind: sdd.DocPlan, Body: "# Plan"})(t, e, 0)
			task, err := e.CreateTask(ctx, me, sdd.TaskInput{Spec: "s", Title: "build"})
			must(t, err)
			review := sdd.SpecReview
			_, err = e.UpdateSpec(ctx, me, "s", sdd.SpecPatch{Status: &review})
			must(t, err)
			if c.before != nil {
				c.before(t, e, task.ID)
			}
			page := start(t, e, api.Local(me)) + "/specs/s/approvals"
			approve := func() {
				t.Helper()
				if resp, body := post(t, page, url.Values{"verdict": {"approve"}}, "tok"); resp.StatusCode != http.StatusSeeOther {
					t.Fatalf("approve = %d\n%s", resp.StatusCode, body)
				}
			}
			const heading = "Changed since the last approval"
			approve()

			c.change(t, e, task.ID)
			_, body := get(t, page)
			wantAll(t, body, heading, "<li>"+c.want+"</li>")

			approve()
			later, err := e.CreateTask(ctx, me, sdd.TaskInput{Spec: "s", Title: "later"})
			must(t, err)
			_, body = get(t, page)
			wantAll(t, body, heading, "<li>"+later.Ref().String()+" added: later</li>")
			if strings.Contains(body, "<li>"+c.want+"</li>") {
				t.Errorf("a change from before the new approval is still listed:\n%s", body)
			}
		})
	}
}
