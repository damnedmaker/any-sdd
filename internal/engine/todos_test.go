package engine_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

var todoIn = sdd.TodoInput{Title: "Set the key", Body: "run `x`"}

// newTodo adds a to-do to spec s, which has one task.
func newTodo(t *testing.T, e *engine.Engine) (sdd.Todo, sdd.Task) {
	t.Helper()
	task := newTask(t, e, "s", "t", 0)
	return must(e.AddTodo(t.Context(), writer, "s", todoIn)), task
}

func agentWriter(name string) sdd.Principal {
	p := writer
	p.Agent = name
	return p
}

func TestAddTodoTakesTheSpecFromTheTargetAndListsTheWaitingTasks(t *testing.T) {
	e, _ := newEngine(t)
	task := newTask(t, e, "s", "t", 0)
	in := todoIn
	in.Tasks = []sdd.Ref{task.Ref()}
	got := must(e.AddTodo(t.Context(), writer, task.Ref().String(), in))
	if got.Spec != "s" || got.State != sdd.TodoOpen || got.Title != in.Title || got.Body != in.Body ||
		len(got.Tasks) != 1 || got.Tasks[0] != task.Ref() || got.CreatedBy != writer.Subject || got.CreatedAt.IsZero() {
		t.Fatalf("todo = %+v", got)
	}
}

func TestAddTodoRefusesBadInput(t *testing.T) {
	e, _ := newEngine(t)
	newTask(t, e, "s", "t", 0)
	other := newTask(t, e, "o", "t", 0)
	for name, in := range map[string]sdd.TodoInput{
		"no title":                 {Body: "b"},
		"no instructions":          {Title: "t", Body: " "},
		"task of another spec":     {Title: "t", Body: "b", Tasks: []sdd.Ref{other.Ref()}},
		"a spec as a waiting task": {Title: "t", Body: "b", Tasks: []sdd.Ref{{Type: sdd.NodeSpec, ID: 1}}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.AddTodo(t.Context(), writer, "s", in)
			wantErr(t, err, sdd.ErrInvalid)
		})
	}
}

func TestAnAgentAddsAndReopensATodoOnlyOnASpecItStarted(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	d, task := newTodo(t, e)
	agent := agentWriter("ai/dev")
	must(e.TickTodo(ctx, writer, d.ID, ""))
	_, err := e.AddTodo(ctx, agent, "s", todoIn)
	wantErr(t, err, sdd.ErrTodoAgent)
	_, err = e.ReopenTodo(ctx, agent, d.ID, "failed")
	wantErr(t, err, sdd.ErrTodoAgent)
	must(e.UpdateTask(ctx, agent, task.ID, taskStatus(sdd.TaskInProgress)))
	must(e.AddTodo(ctx, agent, "s", todoIn))
	must(e.ReopenTodo(ctx, agent, d.ID, "failed"))
}

func TestOnlyAPersonTicksATodoOrReportsAProblem(t *testing.T) {
	e, _ := newEngine(t)
	d, task := newTodo(t, e)
	agent := agentWriter("ai/dev")
	must(e.UpdateTask(t.Context(), agent, task.ID, taskStatus(sdd.TaskInProgress)))
	_, err := e.TickTodo(t.Context(), agent, d.ID, "")
	wantErr(t, err, sdd.ErrTodoPerson)
	_, err = e.TodoProblem(t.Context(), agent, d.ID, "broken")
	wantErr(t, err, sdd.ErrTodoPerson)
}

func TestTickRecordsWhoAndWhenOnce(t *testing.T) {
	e, _ := newEngine(t)
	d, _ := newTodo(t, e)
	got := must(e.TickTodo(t.Context(), writer, d.ID, "did it"))
	if got.State != sdd.TodoDone || got.Note != "did it" || got.DoneBy != writer.Subject || got.DoneAt == nil {
		t.Fatalf("todo = %+v", got)
	}
	_, err := e.TickTodo(t.Context(), writer, d.ID, "")
	wantErr(t, err, sdd.ErrConflict)
}

func TestAProblemKeepsTheTodoOpenAndReopenReturnsTheSameOne(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	d, _ := newTodo(t, e)
	if got := must(e.TodoProblem(ctx, writer, d.ID, "no access")); got.State != sdd.TodoOpen || got.Note != "no access" {
		t.Fatalf("after problem = %+v", got)
	}
	must(e.TickTodo(ctx, writer, d.ID, ""))
	got := must(e.ReopenTodo(ctx, writer, d.ID, "still off"))
	if got.ID != d.ID || got.State != sdd.TodoOpen || got.DoneBy != "" || got.DoneAt != nil || got.Note != "no access\n\nstill off" {
		t.Fatalf("after reopen = %+v", got)
	}
}

func TestAnAgentWithdrawsATodo(t *testing.T) {
	e, _ := newEngine(t)
	d, _ := newTodo(t, e)
	got := must(e.WithdrawTodo(t.Context(), agentWriter("ai/dm"), d.ID, "not needed"))
	if got.State != sdd.TodoWithdrawn || got.Note != "not needed" {
		t.Fatalf("todo = %+v", got)
	}
}

func TestTodoChangesNeedTheirNote(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	d, _ := newTodo(t, e)
	_, err := e.WithdrawTodo(ctx, writer, d.ID, "")
	wantErr(t, err, sdd.ErrInvalid)
	_, err = e.TodoProblem(ctx, writer, d.ID, " ")
	wantErr(t, err, sdd.ErrInvalid)
	must(e.TickTodo(ctx, writer, d.ID, ""))
	_, err = e.ReopenTodo(ctx, writer, d.ID, "")
	wantErr(t, err, sdd.ErrInvalid)
}

func TestEveryTodoChangeIsAnEvent(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	d, _ := newTodo(t, e)
	must(e.TodoProblem(ctx, writer, d.ID, "p"))
	must(e.TickTodo(ctx, writer, d.ID, ""))
	must(e.ReopenTodo(ctx, writer, d.ID, "r"))
	must(e.WithdrawTodo(ctx, writer, d.ID, "w"))
	var ops []string
	for _, ev := range must(e.History(ctx, writer, sdd.HistoryFilter{Spec: "s"})) {
		if ev.Kind == sdd.EvTodo {
			ops = append(ops, ev.Detail["op"])
		}
	}
	if got := strings.Join(ops, " "); got != "added problem done reopened withdrawn" {
		t.Fatalf("ops = %q", got)
	}
}

func TestATodoKeepsAnApprovedSpecApproved(t *testing.T) {
	e, _ := newEngine(t)
	inReview(t, e, "s")
	must(e.Approve(t.Context(), approver, "s", sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
	must(e.AddTodo(t.Context(), writer, "s", todoIn))
	if got := must(e.GetSpec(t.Context(), writer, "s")).Spec.Status; got != sdd.SpecApproved {
		t.Fatalf("status = %s", got)
	}
}

func TestTodosAreListedBySpecPriorityThenAge(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	specsIn(t, e, "first", "second")
	var want []int64
	b := must(e.AddTodo(ctx, writer, "second", todoIn))
	for range 2 {
		want = append(want, must(e.AddTodo(ctx, writer, "first", todoIn)).ID)
	}
	want = append(want, b.ID)
	var got []int64
	for _, d := range must(e.ListTodos(ctx, writer, sdd.TodoFilter{State: sdd.TodoOpen})) {
		got = append(got, d.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestOpenTodosOfAnArchivedSpecAreNotListed(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	newTodo(t, e)
	must(e.UpdateSpec(ctx, writer, "s", status(sdd.SpecArchived)))
	if got := must(e.ListTodos(ctx, writer, sdd.TodoFilter{State: sdd.TodoOpen})); len(got) != 0 {
		t.Fatalf("open = %+v", got)
	}
}

func TestAFullNoteDropsItsOldestTextInsteadOfRefusing(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	d, _ := newTodo(t, e)
	for _, c := range []string{"a", "b", "c", "d", "e"} {
		must(e.TodoProblem(ctx, writer, d.ID, strings.Repeat(c, 2000)))
	}
	must(e.WithdrawTodo(ctx, writer, d.ID, "gone"))
	got := must(e.ReopenTodo(ctx, writer, d.ID, "redo"))
	if len([]rune(got.Note)) != 8000 || !strings.HasSuffix(got.Note, "e\n\ngone\n\nredo") || strings.Contains(got.Note, "a") {
		t.Fatalf("note of %d runes ends %q", len([]rune(got.Note)), got.Note[max(0, len(got.Note)-20):])
	}
}

func TestTasksAndTodosShareOneNumbering(t *testing.T) {
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		d, task := newTodo(t, e)
		if d.ID != int64(task.ID)+1 {
			t.Fatalf("to-do %d after task %d", d.ID, task.ID)
		}
		_, err := e.GetTask(ctx, writer, sdd.TaskID(d.ID))
		wantErr(t, err, sdd.ErrInvalid)
		if want := fmt.Sprintf("T-%d is a to-do", d.ID); !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want %q", err, want)
		}
		// drawn at once, no number is given twice
		ids := make(chan int64, 10)
		var wg sync.WaitGroup
		for i := range cap(ids) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if i%2 == 0 {
					x, err := e.AddTodo(ctx, writer, "s", todoIn)
					if err != nil {
						t.Error(err)
					}
					ids <- x.ID
					return
				}
				x, err := e.CreateTask(ctx, writer, sdd.TaskInput{Spec: "s", Title: "t", Labels: []string{sdd.LabelResearch}})
				if err != nil {
					t.Error(err)
				}
				ids <- int64(x.ID)
			}()
		}
		wg.Wait()
		close(ids)
		seen := map[int64]bool{int64(task.ID): true, d.ID: true}
		for id := range ids {
			if seen[id] {
				t.Errorf("number %d given twice", id)
			}
			seen[id] = true
		}
	})
}
