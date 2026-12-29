package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// registerTasks adds the task and edge pages.
func registerTasks(page pageRegistrar) {
	page("GET /tasks", (*handler).taskList)
	page("GET /tasks/new", (*handler).taskNew)
	page("POST /tasks", (*handler).taskCreate)
	page("GET /tasks/{id}", (*handler).taskPage)
	page("GET /tasks/{id}/edit", (*handler).taskEdit)
	page("POST /tasks/{id}", (*handler).taskUpdate)
	page("POST /tasks/{id}/status", (*handler).taskStatus)
	page("POST /edges", (*handler).edgeAdd)
	page("POST /edges/delete", (*handler).edgeRemove)
}

var taskStatuses = []sdd.TaskStatus{sdd.TaskTodo, sdd.TaskInProgress, sdd.TaskReview, sdd.TaskDone, sdd.TaskDropped}

func badInput(format string, a ...any) error {
	return fmt.Errorf("%w: %s", sdd.ErrInvalid, fmt.Sprintf(format, a...))
}

func taskID(s string) (sdd.TaskID, error) {
	n, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(s), "T-"), 10, 64)
	if err != nil || n <= 0 {
		return 0, badInput("bad task id %q", s)
	}
	return sdd.TaskID(n), nil
}

// back returns a same-site path from the form's "back" field, else def: a
// plain absolute path with no scheme, host, backslash or control character.
func back(r *http.Request, def string) string {
	b := r.PostFormValue("back")
	if !strings.HasPrefix(b, "/") || strings.HasPrefix(b, "//") || strings.ContainsFunc(b, func(c rune) bool { return c < 0x20 || c == 0x7f || c == '\\' }) {
		return def
	}
	u, err := url.Parse(b)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || strings.HasPrefix(u.Path, "//") {
		return def
	}
	return b
}

func (h *handler) taskList(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := sdd.TaskFilter{Spec: q.Get("spec"), Status: sdd.TaskStatus(q.Get("status")), Assignee: q.Get("assignee")}
	switch q.Get("blocked") {
	case "yes", "no":
		b := q.Get("blocked") == "yes"
		f.Blocked = &b
	}
	tasks, err := h.o.Service.ListTasks(r.Context(), p, f)
	if err != nil {
		return err
	}
	name := "tasks.html"
	if isHTMX(r) {
		name = "taskrows"
	}
	h.render(w, r, http.StatusOK, name, map[string]any{
		"Title": "Tasks", "Subject": p.Subject, "Tasks": tasks, "Filter": f,
		"Blocked": q.Get("blocked"), "Statuses": taskStatuses,
	})
	return nil
}

func (h *handler) taskNew(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	h.render(w, r, http.StatusOK, "taskform.html", map[string]any{
		"Title": "New task", "Subject": p.Subject, "Action": "/tasks",
		"Task": sdd.Task{Spec: q.Get("spec")}, "PartOf": q.Get("part_of"), "New": true,
	})
	return nil
}

func (h *handler) taskCreate(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	in := sdd.TaskInput{
		Spec: r.PostFormValue("spec"), Title: r.PostFormValue("title"), Body: r.PostFormValue("body"),
		Kind: sdd.TaskKind(r.PostFormValue("kind")), Assignee: r.PostFormValue("assignee"),
	}
	if r.PostFormValue("research") != "" {
		in.Labels = []string{sdd.LabelResearch}
	}
	if s := r.PostFormValue("part_of"); strings.TrimSpace(s) != "" {
		id, err := taskID(s)
		if err != nil {
			return err
		}
		in.PartOf = id
	}
	t, err := h.o.Service.CreateTask(r.Context(), p, in)
	if err != nil {
		return err
	}
	http.Redirect(w, r, taskURL(t.ID), http.StatusSeeOther)
	return nil
}

func taskURL(id sdd.TaskID) string { return "/tasks/" + strconv.FormatInt(int64(id), 10) }

type taskLink struct {
	Edge  sdd.Edge `json:"edge"`
	Other sdd.Node `json:"other"`
	Href  string   `json:"href"`
}

// graphNodes indexes the nodes of g.
func graphNodes(g sdd.Graph) map[sdd.Ref]sdd.Node {
	out := make(map[sdd.Ref]sdd.Node, len(g.Nodes))
	for _, n := range g.Nodes {
		out[n.Ref] = n
	}
	return out
}

type taskPageData struct {
	Task       sdd.Task         `json:"task"`
	BlockedBy  []taskLink       `json:"blocked_by"`
	DependsOn  []taskLink       `json:"depends_on"`
	RequiredBy []taskLink       `json:"required_by"`
	PartOf     []taskLink       `json:"part_of"`
	Children   []taskLink       `json:"children"`
	Next       []sdd.TaskStatus `json:"next"`
	Links      []sdd.Link       `json:"links"`
}

func (h *handler) buildTaskPage(ctx context.Context, p sdd.Principal, idText string) (taskPageData, error) {
	id, err := taskID(idText)
	if err != nil {
		return taskPageData{}, err
	}
	t, err := h.o.Service.GetTask(ctx, p, id)
	if err != nil {
		return taskPageData{}, err
	}
	g, err := h.o.Service.Graph(ctx, p, t.Spec)
	if err != nil {
		return taskPageData{}, err
	}
	titles := graphNodes(g)
	status := map[sdd.Ref]string{}
	for _, n := range g.Nodes {
		status[n.Ref] = n.Status
	}
	mk := func(e sdd.Edge, o sdd.Ref) taskLink {
		return taskLink{e, titles[o], refURL(o)}
	}
	unmet := map[sdd.Ref]bool{}
	for _, r := range sdd.BlockedBy(g.Edges, status)[t.Ref()] {
		unmet[r] = true
	}
	d := taskPageData{Task: t, BlockedBy: []taskLink{}, DependsOn: []taskLink{}, RequiredBy: []taskLink{}, PartOf: []taskLink{}, Children: []taskLink{}, Next: []sdd.TaskStatus{}}
	for _, e := range g.Edges {
		switch {
		case e.From == t.Ref() && e.Relation == sdd.RelDependsOn && unmet[e.To]:
			d.BlockedBy = append(d.BlockedBy, mk(e, e.To))
		case e.From == t.Ref() && e.Relation == sdd.RelDependsOn:
			d.DependsOn = append(d.DependsOn, mk(e, e.To))
		case e.To == t.Ref() && e.Relation == sdd.RelDependsOn:
			d.RequiredBy = append(d.RequiredBy, mk(e, e.From))
		case e.From == t.Ref() && e.Relation == sdd.RelPartOf:
			d.PartOf = append(d.PartOf, mk(e, e.To))
		case e.To == t.Ref() && e.Relation == sdd.RelPartOf:
			d.Children = append(d.Children, mk(e, e.From))
		}
	}
	if d.Links, err = h.links(ctx, p, t.Ref().String()); err != nil {
		return taskPageData{}, err
	}
	for _, s := range taskStatuses {
		if sdd.TaskTransition(t.Status, s) == nil {
			d.Next = append(d.Next, s)
		}
	}
	return d, nil
}

func (h *handler) taskPage(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	d, err := h.taskData(p, r)
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "task.html", d)
	return nil
}

func (h *handler) taskData(p sdd.Principal, r *http.Request) (map[string]any, error) {
	d, err := h.buildTaskPage(r.Context(), p, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"Title": "T-" + strconv.FormatInt(int64(d.Task.ID), 10), "Subject": p.Subject, "Task": d.Task,
		"BlockedBy": d.BlockedBy, "DependsOn_": d.DependsOn, "RequiredBy": d.RequiredBy, "PartOfEdges": d.PartOf, "Children": d.Children, "Next": d.Next, "Back": taskURL(d.Task.ID),
		"PartOf": sdd.RelPartOf, "DependsOn": sdd.RelDependsOn,
		"Links": d.Links, "LinkTarget": d.Task.Ref().String(),
	}, nil
}

func (h *handler) taskEdit(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	id, err := taskID(r.PathValue("id"))
	if err != nil {
		return err
	}
	t, err := h.o.Service.GetTask(r.Context(), p, id)
	if err != nil {
		return err
	}
	// the first 1000 events of the task; the engine refuses a change anyway
	evs, err := h.o.Service.History(r.Context(), p, sdd.HistoryFilter{Task: id, Limit: 1000})
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "taskform.html", map[string]any{
		"Title": "Edit T-" + strconv.FormatInt(int64(t.ID), 10), "Subject": p.Subject,
		"Action": taskURL(t.ID), "Task": t, "Locked": sdd.WorkStarted(t.Status, evs),
	})
	return nil
}

func (h *handler) taskUpdate(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	id, err := taskID(r.PathValue("id"))
	if err != nil {
		return err
	}
	assignee := r.PostFormValue("assignee")
	patch := sdd.TaskPatch{Assignee: &assignee}
	// the form of a locked task has no title and body fields
	if r.PostForm.Has("title") {
		title := r.PostForm.Get("title")
		patch.Title = &title
	}
	if r.PostForm.Has("body") {
		body := r.PostForm.Get("body")
		patch.Body = &body
	}
	if _, err := h.o.Service.UpdateTask(r.Context(), p, id, patch); err != nil {
		return err
	}
	http.Redirect(w, r, taskURL(id), http.StatusSeeOther)
	return nil
}

func (h *handler) taskStatus(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	id, err := taskID(r.PathValue("id"))
	if err != nil {
		return err
	}
	st := sdd.TaskStatus(r.PostFormValue("status"))
	if _, err := h.o.Service.UpdateTask(r.Context(), p, id, sdd.TaskPatch{Status: &st}); err != nil {
		d, derr := h.taskData(p, r)
		if derr != nil {
			return derr
		}
		return h.formFail(w, r, err, "task.html", d)
	}
	http.Redirect(w, r, back(r, taskURL(id)), http.StatusSeeOther)
	return nil
}

func formEdge(r *http.Request) (sdd.Edge, error) {
	from, err := sdd.ParseRef(r.PostFormValue("from"))
	if err != nil {
		return sdd.Edge{}, err
	}
	to, err := sdd.ParseRef(r.PostFormValue("to"))
	if err != nil {
		return sdd.Edge{}, err
	}
	return sdd.Edge{From: from, Relation: sdd.Relation(r.PostFormValue("relation")), To: to}, nil
}

func (h *handler) edgeAdd(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.edgeChange(p, w, r, func(e sdd.Edge) error { _, err := h.o.Service.AddEdge(r.Context(), p, e); return err })
}

func (h *handler) edgeRemove(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.edgeChange(p, w, r, func(e sdd.Edge) error { return h.o.Service.RemoveEdge(r.Context(), p, e) })
}

// edgeChange applies do to the posted edge; a refusal for a spec shows its message
// on the page of that spec.
func (h *handler) edgeChange(p sdd.Principal, w http.ResponseWriter, r *http.Request, do func(sdd.Edge) error) error {
	e, err := formEdge(r)
	if err != nil {
		return err
	}
	if err := do(e); err != nil {
		if e.From.Type != sdd.NodeSpec {
			return err
		}
		r.SetPathValue("spec", e.From.String())
		d, derr := h.specPageData(p, r)
		if derr != nil {
			return derr
		}
		var missing *sdd.SubjectError // a typed ref that names nothing
		if errors.As(err, &missing) && errors.Is(err, sdd.ErrNotFound) {
			d["Error"] = missing.Subject + " not found"
			h.render(w, r, http.StatusNotFound, "spec.html", d)
			return nil
		}
		return h.formFail(w, r, err, "spec.html", d)
	}
	http.Redirect(w, r, back(r, "/specs"), http.StatusSeeOther)
	return nil
}
