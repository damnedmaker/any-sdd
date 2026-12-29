package web_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

type taskEditService struct {
	sdd.Service
	events []sdd.Event
	patch  sdd.TaskPatch
}

func (f *taskEditService) GetTask(_ context.Context, _ sdd.Principal, id sdd.TaskID) (sdd.Task, error) {
	return sdd.Task{ID: id, Spec: "alpha", Title: "build", Body: "text", Status: sdd.TaskTodo}, nil
}

func (f *taskEditService) History(context.Context, sdd.Principal, sdd.HistoryFilter) ([]sdd.Event, error) {
	return f.events, nil
}

func (f *taskEditService) UpdateTask(_ context.Context, _ sdd.Principal, id sdd.TaskID, p sdd.TaskPatch) (sdd.Task, error) {
	f.patch = p
	return sdd.Task{ID: id}, nil
}

func TestLockedTaskFormOffersNoText(t *testing.T) {
	f := &taskEditService{}
	base := start(t, f, local())
	_, body := get(t, base+"/tasks/1/edit")
	wantAll(t, body, `name="title"`, `name="body"`)

	f.events = []sdd.Event{{Kind: sdd.EvTaskStatus, Detail: map[string]string{"to": string(sdd.TaskInProgress)}}}
	_, body = get(t, base+"/tasks/1/edit")
	wantAll(t, body, "title and body are locked", "build", "text", `name="assignee"`)
	if strings.Contains(body, `name="title"`) || strings.Contains(body, `name="body"`) {
		t.Errorf("locked form still edits the text:\n%s", body)
	}

	resp, _ := post(t, base+"/tasks/1", url.Values{"assignee": {"bob"}}, "t")
	if resp.StatusCode != http.StatusSeeOther || f.patch.Title != nil || f.patch.Body != nil || f.patch.Assignee == nil || *f.patch.Assignee != "bob" {
		t.Fatalf("status = %d, patch = %+v", resp.StatusCode, f.patch)
	}
}
