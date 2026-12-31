package web_test

import (
	"context"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

type attentionService struct {
	boardService
	spec sdd.Spec
	task sdd.Task
}

func (f *attentionService) GetSpec(context.Context, sdd.Principal, string) (sdd.SpecView, error) {
	return sdd.SpecView{Spec: f.spec, BlockedBy: []sdd.Ref{{Type: sdd.NodeSpec, ID: 9}, {Type: sdd.NodeTask, ID: 3}}}, nil
}

func (f *attentionService) ListDecisions(context.Context, sdd.Principal, sdd.DecisionFilter) ([]sdd.Decision, error) {
	if f.spec.OpenQuestion != "" {
		return []sdd.Decision{{ID: f.spec.OpenDecisions[0], Question: f.spec.OpenQuestion}}, nil
	}
	return nil, nil
}

func (f *attentionService) ListSubscriptions(context.Context, sdd.Principal, string) ([]sdd.Subscription, error) {
	return nil, nil
}

func (f *attentionService) ListTasks(context.Context, sdd.Principal, sdd.TaskFilter) ([]sdd.Task, error) {
	return []sdd.Task{f.task}, nil
}

func (f *attentionService) GetTask(context.Context, sdd.Principal, sdd.TaskID) (sdd.Task, error) {
	return f.task, nil
}

func (f *attentionService) Graph(context.Context, sdd.Principal, string) (sdd.Graph, error) {
	me, on := f.task.Ref(), sdd.Ref{Type: sdd.NodeTask, ID: 3}
	return sdd.Graph{Spec: "s", Nodes: []sdd.Node{
		{Ref: me, Title: "me", Status: "todo", Blocked: true},
		{Ref: on, Title: "on", Status: "todo"},
	}, Edges: []sdd.Edge{{From: me, To: on, Relation: sdd.RelDependsOn}}}, nil
}

func TestRedMarkOnBoardListAndSpecPage(t *testing.T) {
	question := `<a class="qmark" href="/specs/s/approvals#decision-7" title="2 open questions" aria-label="S-1: 2 open questions" draggable="false">`
	blocker := `<a class="qmark" href="/tasks/12" title="1 open blocker" aria-label="S-1: 1 open blocker" draggable="false">`
	both := sdd.Spec{OpenDecisions: []int64{7, 8}, OpenBlockers: []sdd.TaskID{12}}
	only := sdd.Spec{OpenBlockers: []sdd.TaskID{12, 13}}
	for name, tc := range map[string]struct {
		status sdd.SpecStatus
		spec   sdd.Spec
		want   string
	}{
		"draft, the question wins":     {sdd.SpecDraft, both, question},
		"review":                       {sdd.SpecReview, both, question},
		"approved":                     {sdd.SpecApproved, both, question},
		"in progress, blockers only":   {sdd.SpecInProgress, only, strings.ReplaceAll(blocker, "1 open blocker", "2 open blockers")},
		"one blocker":                  {sdd.SpecInProgress, sdd.Spec{OpenBlockers: []sdd.TaskID{12}}, blocker},
		"an open to-do":                {sdd.SpecInProgress, sdd.Spec{OpenTodos: []sdd.SpecTodo{{ID: 4, Title: "move"}}}, `<a class="qmark" href="/todo#todo-4" title="1 open to-do" aria-label="S-1: 1 open to-do" draggable="false">`},
		"done":                         {sdd.SpecDone, both, ""},
		"archived":                     {sdd.SpecArchived, both, ""},
		"nothing open, only dependent": {sdd.SpecDraft, sdd.Spec{Blocked: true, BlockedBy: []sdd.Ref{{Type: sdd.NodeSpec, ID: 9}, {Type: sdd.NodeTask, ID: 3}}}, `<a class="qmark chain" href="/specs/S-9" title="after S-9, T-3" aria-label="S-1: after S-9, T-3" draggable="false">`},
	} {
		t.Run(name, func(t *testing.T) {
			s := tc.spec
			s.ID, s.Name, s.Title, s.Status = 1, "s", "T", tc.status
			base := start(t, &attentionService{boardService: boardService{specs: []sdd.Spec{s}}, spec: s}, local())
			for _, page := range []string{"/", "/specs?status=" + string(tc.status), "/specs/s"} {
				_, body := get(t, base+page)
				if tc.want == "" {
					if strings.Contains(body, `class="qmark"`) {
						t.Errorf("%s: has a mark:\n%s", page, body)
					}
					continue
				}
				wantAll(t, body, tc.want)
			}
		})
	}
}

func TestBadgesSayAndLinkWhatATaskWaitsFor(t *testing.T) {
	spec := sdd.Spec{ID: 1, Name: "s", Status: sdd.SpecDraft}
	on := []sdd.Ref{{Type: sdd.NodeTask, ID: 3}}
	task := sdd.Task{ID: 2, Spec: "s", Status: sdd.TaskTodo, Blocked: true}
	ordered, asked, todo := task, task, task
	ordered.BlockedBy = on
	asked.BlockedBy, asked.BlockedByDecisions = on, []int64{5}
	todo.BlockedByTodos = []int64{4}
	after := `<a class="badge after" href="/tasks/3">after T-3</a>`
	badge := func(href string) string { return `<a class="badge blocked" href="` + href + `">blocked</a>` }
	for name, tc := range map[string]struct {
		page string
		task sdd.Task
		want string
	}{
		"list, task order":         {"/tasks", ordered, after},
		"page, task order":         {"/tasks/2", ordered, after},
		"graph, task order":        {"/specs/s/graph", ordered, after},
		"page, question and order": {"/tasks/2", asked, badge("/specs/s/approvals#decision-5")},
		"page, to-do":              {"/tasks/2", todo, badge("/todo#todo-4")},
	} {
		t.Run(name, func(t *testing.T) {
			svc := &attentionService{boardService: boardService{specs: []sdd.Spec{spec}}, spec: spec, task: tc.task}
			_, body := get(t, start(t, svc, local())+tc.page)
			wantAll(t, body, tc.want)
		})
	}
}

func TestBoardCardSaysTheFirstReasonAndTheSpecPageAll(t *testing.T) {
	spec := sdd.Spec{ID: 1, Name: "s", Status: sdd.SpecDraft, Blocked: true, BlockedBy: []sdd.Ref{{Type: sdd.NodeSpec, ID: 9}},
		OpenDecisions: []int64{7}, OpenQuestion: "which way?",
		OpenTodos: []sdd.SpecTodo{{ID: 4, Title: "move 11 specs"}}, OpenBlockers: []sdd.TaskID{12}}
	svc := &attentionService{boardService: boardService{specs: []sdd.Spec{spec}}, spec: spec}
	base := start(t, svc, local())
	_, board := get(t, base+"/")
	wantAll(t, board, `<p class="reason"><a href="/specs/s/approvals#decision-7">Question: which way?</a></p>`)
	if strings.Contains(board, "move 11 specs") {
		t.Errorf("board has more than the first reason:\n%s", board)
	}
	_, page := get(t, base+"/specs/s")
	wantAll(t, page,
		`<li><a href="/specs/s/approvals#decision-7">Question: which way?</a></li>`,
		`<li><a href="/todo#todo-4">To do: move 11 specs</a></li>`,
		`<li><a href="/tasks/12">Open blocker T-12</a></li>`,
		`<li><a href="/specs/S-9">After S-9</a></li>`,
		`<li><a href="/tasks/3">After T-3</a></li>`)
}
