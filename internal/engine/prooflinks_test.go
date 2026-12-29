package engine_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/engine"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

const prURL = "https://example.com/acme/app/pull/1"

func TestLinksOnSpecAndTasks(t *testing.T) {
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		task := newTask(t, e, "s", "t", 0)
		ref := task.Ref().String()
		issue := must(e.AddLink(ctx, writer, "s", sdd.LinkInput{Kind: sdd.LinkIssue, URL: "https://example.com/acme/app/issues/7"}))
		pr := must(e.AddLink(ctx, writer, ref, sdd.LinkInput{Kind: sdd.LinkPullRequest, URL: prURL}))
		if issue.Task != nil || pr.Task == nil || *pr.Task != task.Ref() || pr.Spec != "s" || pr.CreatedBy != writer.Subject {
			t.Errorf("links = %+v, %+v", issue, pr)
		}
		if got := must(e.ListLinks(ctx, writer, "s")); len(got) != 2 || got[0].ID != issue.ID || got[1].ID != pr.ID {
			t.Errorf("spec links = %+v, want its own and its tasks'", got)
		}
		if got := must(e.ListLinks(ctx, writer, ref)); len(got) != 1 || got[0].ID != pr.ID {
			t.Errorf("task links = %+v", got)
		}
		_, err := e.AddLink(ctx, writer, ref, sdd.LinkInput{Kind: sdd.LinkPullRequest, URL: prURL})
		wantErr(t, err, sdd.ErrExists)
		if err := e.RemoveLink(ctx, writer, pr.ID); err != nil {
			t.Fatal(err)
		}
		if got := must(e.ListLinks(ctx, writer, ref)); len(got) != 0 {
			t.Errorf("after remove = %+v", got)
		}
		wantErr(t, e.RemoveLink(ctx, writer, pr.ID), sdd.ErrNotFound)
		evs := must(e.History(ctx, writer, sdd.HistoryFilter{}))
		last := evs[len(evs)-1]
		if last.Kind != sdd.EvLinkRemoved || last.Entity != task.Ref() || last.Detail["url"] != prURL || last.Detail["kind"] != string(sdd.LinkPullRequest) {
			t.Errorf("last event = %+v", last)
		}
	})
}

func TestLinkRefused(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	newTask(t, e, "s", "t", 0)
	for name, in := range map[string]sdd.LinkInput{
		"unknown kind": {Kind: "branch", URL: prURL},
		"no url":       {Kind: sdd.LinkCommit},
		"script url":   {Kind: sdd.LinkCommit, URL: "javascript:alert(1)"},
		"relative url": {Kind: sdd.LinkCommit, URL: "/pull/1"},
		"login in url": {Kind: sdd.LinkCommit, URL: "https://bot:placeholder@example.com/c/1"},
		"space in url": {Kind: sdd.LinkCommit, URL: "https://example.com/a b"},
		"overlong url": {Kind: sdd.LinkCommit, URL: "https://example.com/" + strings.Repeat("a", 2000)},
	} {
		if _, err := e.AddLink(ctx, writer, "s", in); !errors.Is(err, sdd.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	l := must(e.AddLink(ctx, writer, "s", sdd.LinkInput{Kind: sdd.LinkRelease, URL: prURL}))
	_, err := e.AddLink(ctx, reader, "s", sdd.LinkInput{Kind: sdd.LinkCIRun, URL: prURL + "/checks"})
	wantErr(t, err, sdd.ErrForbidden)
	wantErr(t, e.RemoveLink(ctx, reader, l.ID), sdd.ErrForbidden)
	archived := sdd.SpecArchived
	must(e.UpdateSpec(ctx, writer, "s", sdd.SpecPatch{Status: &archived}))
	wantErr(t, e.RemoveLink(ctx, writer, l.ID), sdd.ErrConflict)
	_, err = e.AddLink(ctx, writer, "s", sdd.LinkInput{Kind: sdd.LinkCommit, URL: prURL})
	wantErr(t, err, sdd.ErrConflict)
}

// A secret in a URL would stay in history and backups.
func TestLinkURLWithCredentialRefused(t *testing.T) {
	const secret = "placeholder"
	for _, suffix := range []string{
		"?token=", "?access_token=", "?private_token=", "?secret=", "?password=", "?key=", "?api_key=",
		"?sig=", "?signature=", "?apikey=", "?APIKey=", "?refresh_token=", "?client_secret=", "?X-Goog-Signature=", "?X-Goog-Credential=", "?X-Amz-Signature=", "?X-Amz-Credential=",
		"?pr=1&TOKEN=", "?pr=1;token=", "?%74oken=", "#access_token=", "#state=1&token=", "#/run?token=",
	} {
		err := sdd.LinkInput{Kind: sdd.LinkCIRun, URL: prURL + suffix + secret}.Validate()
		if !errors.Is(err, sdd.ErrInvalid) || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "example.com") {
			t.Errorf("%s: err = %v", suffix, err)
		}
	}
	for _, suffix := range []string{"?pr=1", "?check_suite_focus=true", "?monkey=1", "?tokens=1", "#L10", "#password"} {
		if err := (sdd.LinkInput{Kind: sdd.LinkCIRun, URL: prURL + suffix}).Validate(); err != nil {
			t.Errorf("%s: err = %v", suffix, err)
		}
	}
}

func TestLinksStayInTheirTenant(t *testing.T) {
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		newTask(t, e, "s", "t", 0)
		l := must(e.AddLink(ctx, writer, "s", sdd.LinkInput{Kind: sdd.LinkCommit, URL: prURL}))
		other := who("b", "w")
		_, err := e.ListLinks(ctx, other, "s")
		wantErr(t, err, sdd.ErrNotFound)
		wantErr(t, e.RemoveLink(ctx, other, l.ID), sdd.ErrNotFound)
		if got := must(e.ListLinks(ctx, writer, "s")); len(got) != 1 {
			t.Errorf("links = %+v", got)
		}
	})
}
