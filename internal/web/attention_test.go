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
		"done":                         {sdd.SpecDone, both, ""},
		"archived":                     {sdd.SpecArchived, both, ""},
		"nothing open, only dependent": {sdd.SpecDraft, sdd.Spec{Blocked: true}, ""},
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

func TestBlockedBadgesAndBlockersLinkToWhatTheyWaitFor(t *testing.T) {
	spec := sdd.Spec{ID: 1, Name: "s", Status: sdd.SpecDraft, Blocked: true, BlockedBy: []sdd.Ref{{Type: sdd.NodeSpec, ID: 9}}}
	onTask := sdd.Task{ID: 2, Spec: "s", Status: sdd.TaskTodo, Blocked: true, BlockedBy: []sdd.Ref{{Type: sdd.NodeTask, ID: 3}}}
	onDecision := sdd.Task{ID: 2, Spec: "s", Status: sdd.TaskTodo, Blocked: true, BlockedByDecisions: []int64{5}}
	badge := func(href string) string { return `<a class="badge blocked" href="` + href + `">blocked</a>` }
	for page, tc := range map[string]struct {
		task sdd.Task
		want []string
	}{
		"/":              {onTask, []string{badge("/specs/S-9")}},
		"/specs":         {onTask, []string{badge("/specs/S-9")}},
		"/specs/s":       {onTask, []string{`<li><a href="/specs/S-9">S-9</a></li>`, `<li><a href="/tasks/3">T-3</a></li>`}},
		"/tasks":         {onTask, []string{badge("/tasks/3")}},
		"/tasks/2":       {onDecision, []string{badge("/specs/s/approvals#decision-5")}},
		"/specs/s/graph": {onTask, []string{badge("/tasks/3")}},
	} {
		t.Run(page, func(t *testing.T) {
			svc := &attentionService{boardService: boardService{specs: []sdd.Spec{spec}}, spec: spec, task: tc.task}
			_, body := get(t, start(t, svc, local())+page)
			wantAll(t, body, tc.want...)
		})
	}
}
