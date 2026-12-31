package engine_test

import (
	"testing"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func TestTaskTextIsLockedOnceWorkStarted(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	must(e.CreateSpec(ctx, writer, sdd.SpecInput{Name: "s", Title: "T"}))
	task := must(e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: "t", Body: "a\nb", Labels: []string{sdd.LabelResearch}}))
	title, body, same := "other", "other", "a\r\nb"

	must(e.UpdateTask(ctx, writer, task.ID, sdd.TaskPatch{Title: &task.Title, Body: &task.Body}))
	moveTask(t, e, task.ID, sdd.TaskInProgress, sdd.TaskTodo) // back in todo stays locked
	for _, p := range []sdd.TaskPatch{{Title: &title}, {Body: &body}} {
		_, err := e.UpdateTask(ctx, writer, task.ID, p)
		wantErr(t, err, sdd.ErrConflict)
	}
	// a form sends the whole task back, with CRLF line ends
	assignee := "bob"
	got := must(e.UpdateTask(ctx, writer, task.ID, sdd.TaskPatch{Title: &task.Title, Body: &same, Assignee: &assignee}))
	if got.Title != "t" || got.Body != "a\nb" || got.Assignee != assignee {
		t.Fatalf("task = %+v", got)
	}
	must(e.AddComment(ctx, writer, task.Ref().String(), "still possible"))
}
