package engine_test

import (
	"bytes"
	"database/sql"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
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
		"dropped": {func(t *testing.T, e *engine.Engine) {
			moveTask(t, e, newTask(t, e, "old", "no", 0).ID, sdd.TaskDropped)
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
			if got := names(start(t, e, agent, task.ID).FinishFirst); !slices.Equal(got, want) {
				t.Errorf("finish first = %v, want %v", got, want)
			}
		})
	}

	t.Run("assigned task counts, own spec does not", func(t *testing.T) {
		e, _ := newEngine(t)
		first := startable(t, e, "old", "started")
		start(t, e, other, first.ID)
		must(e.CreateTask(t.Context(), writer, sdd.TaskInput{Spec: "old", Title: "mine", Assignee: agent.Agent, Labels: []string{sdd.LabelResearch}}))
		task := startable(t, e, "new", "t")
		if got := names(start(t, e, agent, task.ID).FinishFirst); !slices.Equal(got, []string{"old"}) {
			t.Errorf("finish first = %v", got)
		}
		// Without an agent name the subject is the caller, who started nothing.
		moveTask(t, e, task.ID, sdd.TaskTodo)
		if got := start(t, e, writer, task.ID).FinishFirst; len(got) != 0 {
			t.Errorf("writer: finish first %v", got)
		}
	})

	t.Run("a human is known by the subject", func(t *testing.T) {
		e, _ := newEngine(t)
		start(t, e, writer, startable(t, e, "old", "started").ID)
		if got := names(start(t, e, writer, startable(t, e, "new", "t").ID).FinishFirst); !slices.Equal(got, []string{"old"}) {
			t.Errorf("finish first = %v", got)
		}
	})

	t.Run("an entry lists only the workable tasks", func(t *testing.T) {
		e, _ := newEngine(t)
		ctx := t.Context()
		first := startable(t, e, "old", "started")
		start(t, e, agent, first.ID)
		moveTask(t, e, first.ID, sdd.TaskReview, sdd.TaskDone)
		rest := newTask(t, e, "old", "rest", 0)
		soak := newTask(t, e, "old", "soak", 0)
		moveTask(t, e, soak.ID, sdd.TaskInProgress, sdd.TaskReview)
		moveTask(t, e, newTask(t, e, "old", "no", 0).ID, sdd.TaskDropped)
		asked := newTask(t, e, "old", "asked", 0)
		must(e.AddDecision(ctx, writer, asked.Ref().String(), question()))
		child := newTask(t, e, "old", "child", newTask(t, e, "old", "parent", 0).ID)

		got := start(t, e, agent, startable(t, e, "new", "t").ID).FinishFirst
		want := []sdd.FinishSpec{{ID: must(e.GetSpec(ctx, writer, "old")).Spec.ID, Name: "old", Tasks: []sdd.FinishTask{
			{ID: rest.ID, Title: "rest", Status: sdd.TaskTodo},
			{ID: soak.ID, Title: "soak", Status: sdd.TaskReview},
			{ID: child.ID, Title: "child", Status: sdd.TaskTodo},
		}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("finish first = %+v, want %+v", got, want)
		}
	})

	t.Run("waiting note", func(t *testing.T) {
		const note = "soak of the release"
		for name, tc := range map[string]struct {
			date, shown string
			listed      bool
		}{
			"date still ahead": {date: "2030-01-03"},
			"date is today":    {date: "2030-01-02", listed: true},
			"date has passed":  {date: "2030-01-01", listed: true},
			"no date":          {shown: note, listed: true},
		} {
			t.Run(name, func(t *testing.T) {
				e, _ := newEngine(t)
				start(t, e, agent, startable(t, e, "old", "started").ID)
				must(e.UpdateSpec(t.Context(), writer, "old", sdd.SpecPatch{Waiting: new(note), WaitingDate: new(tc.date)}))
				task := startable(t, e, "new", "t")
				engine.SetNow(e, func() time.Time { return time.Date(2030, 1, 2, 23, 0, 0, 0, time.UTC) })
				got := start(t, e, agent, task.ID).FinishFirst
				switch {
				case !tc.listed:
					if len(got) != 0 {
						t.Errorf("finish first = %+v, want none", got)
					}
				case len(got) != 1 || got[0].Waiting != tc.shown:
					t.Errorf("finish first = %+v, want old with waiting %q", got, tc.shown)
				}
			})
		}
	})

	t.Run("another tenant's specs are not listed", func(t *testing.T) {
		e, _ := newEngine(t)
		ctx := t.Context()
		b := who("b", "w")
		b.Agent = agent.Agent
		must(e.CreateSpec(ctx, b, sdd.SpecInput{Name: "theirs", Title: "T"}))
		must(e.AddCard(ctx, b, "theirs", sdd.CardInput{Kind: sdd.DocPlan, Title: "Plan"}))
		must(e.PublishOutline(ctx, b, "theirs", sdd.CardKey{Kind: sdd.DocPlan}, nil, ""))
		must(e.UpdateSpec(ctx, b, "theirs", status(sdd.SpecReview)))
		first := must(e.CreateTask(ctx, b, sdd.TaskInput{Spec: "theirs", Title: "one", Assignee: agent.Agent}))
		must(e.Approve(ctx, who("b", "ap"), "theirs", sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
		must(e.UpdateTask(ctx, b, first.ID, taskStatus(sdd.TaskInProgress)))
		if got := start(t, e, agent, startable(t, e, "new", "t").ID).FinishFirst; len(got) != 0 {
			t.Errorf("finish first = %v", got)
		}
	})

	t.Run("a failed read warns on the set logger and lists nothing", func(t *testing.T) {
		e, path := newEngine(t)
		var logged bytes.Buffer
		e.SetLogger(slog.New(slog.NewTextHandler(&logged, nil)))
		for _, name := range []string{"old", "broken"} {
			start(t, e, agent, startable(t, e, name, "started").ID)
		}
		task := startable(t, e, "new", "t")
		db := must(sql.Open("sqlite", "file:"+path))
		defer func() { _ = db.Close() }()
		must(db.ExecContext(t.Context(), `UPDATE events SET detail = '[]' WHERE spec_id = (SELECT id FROM specs WHERE name = 'broken')`))
		if got := start(t, e, agent, task.ID).FinishFirst; got != nil {
			t.Errorf("finish first = %v, want nil", got)
		}
		if !strings.Contains(logged.String(), "list unfinished specs") {
			t.Errorf("log = %q", logged.String())
		}
	})
}

func names(specs []sdd.FinishSpec) (out []string) {
	for _, s := range specs {
		out = append(out, s.Name)
	}
	return out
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
