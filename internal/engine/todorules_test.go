package engine_test

import (
	"slices"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// waiting is the in_progress spec "s" with one task, which an open to-do names.
func waiting(t *testing.T) (*engine.Engine, sdd.Task, sdd.Todo) {
	t.Helper()
	e, _ := newEngine(t)
	approved(t, e, "s")
	task := newTask(t, e, "s", "t", 0)
	moveTask(t, e, task.ID, sdd.TaskInProgress)
	in := todoIn
	in.Tasks = []sdd.Ref{task.Ref()}
	return e, task, must(e.AddTodo(t.Context(), writer, "s", in))
}

func held(t *testing.T, e *engine.Engine, after int64) bool {
	t.Helper()
	return must(e.HoldStart(t.Context(), writer.TenantID, "s", "kagent/x", after))
}

func TestATaskAnOpenTodoNamesWaitsAndHoldsAStart(t *testing.T) {
	e, task, d := waiting(t)
	ctx := t.Context()
	got := must(e.GetTask(ctx, writer, task.ID))
	if !got.Blocked || !slices.Equal(got.BlockedByTodos, []int64{d.ID}) {
		t.Fatalf("task = %+v", got)
	}
	if !held(t, e, 0) {
		t.Fatal("start not held")
	}
	newTask(t, e, "s", "free", 0)
	if held(t, e, 0) {
		t.Fatal("start held with a task the to-do does not name")
	}
	must(e.TickTodo(ctx, writer, d.ID, ""))
	if got := must(e.GetTask(ctx, writer, task.ID)); got.Blocked {
		t.Fatalf("after tick = %+v", got)
	}
}

func TestAProblemLiftsTheHold(t *testing.T) {
	e, _, d := waiting(t)
	must(e.TodoProblem(t.Context(), writer, d.ID, "command failed"))
	if held(t, e, 0) {
		t.Fatal("start held after a problem")
	}
}

func TestSpecsCarryTheirOpenQuestionsAndTodos(t *testing.T) {
	e, task, d := waiting(t)
	ctx := t.Context()
	q := must(e.AddDecision(ctx, writer, task.Ref().String(), question()))
	want := []sdd.SpecTodo{{ID: d.ID, Title: d.Title}}
	for name, s := range map[string]sdd.Spec{
		"list": must(e.ListSpecs(ctx, writer, sdd.SpecFilter{}))[0],
		"get":  must(e.GetSpec(ctx, writer, "s")).Spec,
	} {
		if !slices.Equal(s.OpenDecisions, []int64{q.ID}) || s.OpenQuestion != q.Question || !slices.Equal(s.OpenTodos, want) {
			t.Errorf("%s: decisions %v question %q todos %v", name, s.OpenDecisions, s.OpenQuestion, s.OpenTodos)
		}
	}
}

func TestASpecWithAnOpenTodoIsNotDone(t *testing.T) {
	e, task, d := waiting(t)
	moveTask(t, e, task.ID, sdd.TaskReview, sdd.TaskDone)
	_, err := e.UpdateSpec(t.Context(), writer, "s", status(sdd.SpecDone))
	wantErr(t, err, sdd.ErrConflict)
	must(e.WithdrawTodo(t.Context(), writer, d.ID, "not needed"))
	must(e.UpdateSpec(t.Context(), writer, "s", status(sdd.SpecDone)))
}

func TestClosingTheLastTodoWithNoOpenQuestionIsReady(t *testing.T) {
	tick := func(e *engine.Engine, t *testing.T, id int64) { must(e.TickTodo(t.Context(), writer, id, "")) }
	for name, tc := range map[string]struct {
		rest  func(t *testing.T, e *engine.Engine)
		close func(e *engine.Engine, t *testing.T, id int64)
		want  int
	}{
		"tick": {func(*testing.T, *engine.Engine) {}, tick, 1},
		"withdraw by the agent": {func(*testing.T, *engine.Engine) {}, func(e *engine.Engine, t *testing.T, id int64) {
			must(e.WithdrawTodo(t.Context(), agentWriter("kagent/x"), id, "not needed"))
		}, 1},
		"another to-do is open": {func(t *testing.T, e *engine.Engine) { must(e.AddTodo(t.Context(), writer, "s", todoIn)) }, tick, 0},
		"a question is open":    {func(t *testing.T, e *engine.Engine) { newDecision(t, e, "s", "q?") }, tick, 0},
	} {
		t.Run(name, func(t *testing.T) {
			e, _, d := waiting(t)
			tc.rest(t, e)
			tc.close(e, t, d.ID)
			if n := readyEvents(t, e); n != tc.want {
				t.Fatalf("ready events = %d, want %d", n, tc.want)
			}
		})
	}
}

func TestATickOfASpecWithoutOpenTasksIsReady(t *testing.T) {
	e, _ := newEngine(t)
	approved(t, e, "s")
	d := must(e.AddTodo(t.Context(), writer, "s", todoIn))
	must(e.TickTodo(t.Context(), writer, d.ID, ""))
	if n := readyEvents(t, e); n != 1 {
		t.Fatalf("ready events = %d, want 1", n)
	}
}

func TestAnAnswerIsNotReadyWhileATodoIsOpen(t *testing.T) {
	e, _, _ := waiting(t)
	q := newDecision(t, e, "s", "q?")
	must(choose(t, e, q.ID, 0))
	if n := readyEvents(t, e); n != 0 {
		t.Fatalf("ready events = %d", n)
	}
}

func TestGraphSaysWhichTasksAskForSomething(t *testing.T) {
	e, task, _ := waiting(t)
	for _, n := range must(e.Graph(t.Context(), writer, "s")).Nodes {
		if n.Asks != (n.Ref == task.Ref()) {
			t.Errorf("node %+v", n)
		}
	}
}

func TestAProblemLiftsTheHoldPastAnApprovalWhileTheTodoIsOpen(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	task := newTask(t, e, "s", "t", 0)
	in := todoIn
	in.Tasks = []sdd.Ref{task.Ref()}
	d := must(e.AddTodo(ctx, writer, "s", in))
	must(e.TodoProblem(ctx, writer, d.ID, "command failed"))
	must(e.Approve(ctx, approver, "s", sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
	if held(t, e, 0) {
		t.Fatal("start held after problem then approve")
	}
}
