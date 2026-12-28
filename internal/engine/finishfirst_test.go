package engine_test

import (
	"slices"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/engine"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

func TestTaskStartListsUnfinishedSpecs(t *testing.T) {
	agent := who(tenantA, "w")
	agent.Agent = "kagent/impl"
	other := who(tenantA, "w")
	other.Agent = "kagent/other"

	// Each case prepares spec "old", of which the agent started task "started"
	// and then finished it, leaving what rest adds.
	for name, tc := range map[string]struct {
		rest func(t *testing.T, e *engine.Engine)
		want bool
	}{
		"todo task": {func(t *testing.T, e *engine.Engine) { newTask(t, e, "old", "rest", 0) }, true},
		"task waiting for a soak": {func(t *testing.T, e *engine.Engine) {
			moveTask(t, e, newTask(t, e, "old", "soak", 0).ID, sdd.TaskInProgress, sdd.TaskReview)
		}, true},
		"question on the spec only": {func(t *testing.T, e *engine.Engine) {
			newTask(t, e, "old", "rest", 0)
			must(e.AddDecision(t.Context(), writer, "old", question()))
		}, true},
		"nothing left": {func(*testing.T, *engine.Engine) {}, false},
		"dropped and blocker": {func(t *testing.T, e *engine.Engine) {
			moveTask(t, e, newTask(t, e, "old", "no", 0).ID, sdd.TaskDropped)
			must(e.CreateTask(t.Context(), writer, sdd.TaskInput{Spec: "old", Title: "b", Kind: sdd.KindBlocker}))
		}, false},
		"waits for an answer": {func(t *testing.T, e *engine.Engine) {
			id := newTask(t, e, "old", "rest", 0).ID
			must(e.AddDecision(t.Context(), writer, sdd.Ref{Type: sdd.NodeTask, ID: int64(id)}.String(), question()))
		}, false},
		"parent of a waiting task": {func(t *testing.T, e *engine.Engine) {
			id := newTask(t, e, "old", "child", newTask(t, e, "old", "parent", 0).ID).ID
			must(e.AddDecision(t.Context(), writer, sdd.Ref{Type: sdd.NodeTask, ID: int64(id)}.String(), question()))
		}, false},
		"task depends on unfinished task": {func(t *testing.T, e *engine.Engine) {
			task := newTask(t, e, "old", "rest", 0)
			must(e.AddEdge(t.Context(), writer, dependsOn(task.Ref(), newTask(t, e, "else", "first", 0).Ref())))
		}, false},
		"spec depends on unfinished spec": {func(t *testing.T, e *engine.Engine) {
			newTask(t, e, "old", "rest", 0)
			newTask(t, e, "else", "first", 0)
			dep := must(e.GetSpec(t.Context(), writer, "else")).Spec
			old := must(e.GetSpec(t.Context(), writer, "old")).Spec
			must(e.AddEdge(t.Context(), writer, dependsOn(old.Ref(), dep.Ref())))
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := newEngine(t)
			first := startable(t, e, "old", "started")
			start(t, e, agent, first.ID)
			moveTask(t, e, first.ID, sdd.TaskReview, sdd.TaskDone)
			tc.rest(t, e)
			task := startable(t, e, "new", "t")

			// Another agent owns nothing of "old".
			if got := start(t, e, other, task.ID).FinishFirst; len(got) != 0 {
				t.Errorf("other agent: finish first %v", got)
			}
			moveTask(t, e, task.ID, sdd.TaskTodo)
			var want []string
			if tc.want {
				want = []string{"old"}
			}
			if got := start(t, e, agent, task.ID).FinishFirst; !slices.Equal(got, want) {
				t.Errorf("finish first = %v, want %v", got, want)
			}
		})
	}

	t.Run("assigned task counts, own spec does not", func(t *testing.T) {
		e, _ := newEngine(t)
		first := startable(t, e, "old", "started")
		start(t, e, other, first.ID)
		must(e.CreateTask(t.Context(), writer, sdd.TaskInput{Spec: "old", Title: "mine", Assignee: agent.Agent}))
		task := startable(t, e, "new", "t")
		if got := start(t, e, agent, task.ID).FinishFirst; !slices.Equal(got, []string{"old"}) {
			t.Errorf("finish first = %v", got)
		}
		// Without an agent name the subject is the caller, who started nothing.
		moveTask(t, e, task.ID, sdd.TaskTodo)
		if got := start(t, e, writer, task.ID).FinishFirst; len(got) != 0 {
			t.Errorf("writer: finish first %v", got)
		}
	})
}

func question() sdd.DecisionInput {
	return sdd.DecisionInput{Question: "q", Options: []string{"a", "b"}, Recommended: 0, Chosen: -1}
}

// startable creates spec name, approved, with one todo task.
func startable(t *testing.T, e *engine.Engine, name, title string) sdd.Task {
	t.Helper()
	inReview(t, e, name)
	must(e.Approve(t.Context(), approver, name, sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
	return newTask(t, e, name, title, 0)
}

func start(t *testing.T, e *engine.Engine, p sdd.Principal, id sdd.TaskID) sdd.Task {
	t.Helper()
	return must(e.UpdateTask(t.Context(), p, id, taskStatus(sdd.TaskInProgress)))
}
