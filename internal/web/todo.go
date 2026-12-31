package web

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// registerTodos adds the User ToDo page: what only a person can do.
func registerTodos(page pageRegistrar) {
	page("GET /todo", (*handler).todoPage)
	page("GET /todo/{id}", (*handler).todoItemPage)
	page("POST /todo/{id}/done", (*handler).todoDone)
	page("POST /todo/{id}/problem", (*handler).todoProblem)
}

// principalKey is where guard leaves the principal for render.
type principalKey struct{}

// openTodos is the number next to the menu entry, read only when a page draws
// the menu. A failure leaves the number out and keeps the page.
func (h *handler) openTodos(r *http.Request, p sdd.Principal) func() int {
	return func() int {
		todos, err := h.o.Service.ListTodos(r.Context(), p, sdd.TodoFilter{State: sdd.TodoOpen})
		if err != nil {
			h.o.Log.Warn("ui to-do count failed", "error", err)
		}
		return len(todos)
	}
}

// todoData lists the open to-dos in the order of the service, or with one the
// to-do of that number alone, in any state.
func (h *handler) todoData(p sdd.Principal, r *http.Request, one int64) (map[string]any, error) {
	if one != 0 {
		t, err := h.findTodo(r.Context(), p, one)
		if err != nil {
			return nil, err
		}
		return map[string]any{"Title": t.Ref().String(), "Subject": p.Subject, "Todos": []sdd.Todo{t}, "One": true, "Back": todoURL(one)}, nil
	}
	todos, err := h.o.Service.ListTodos(r.Context(), p, sdd.TodoFilter{State: sdd.TodoOpen})
	if err != nil {
		return nil, err
	}
	return map[string]any{"Title": "User ToDo", "Subject": p.Subject, "Todos": todos}, nil
}

// findTodo is the to-do id of p's tenant; the service lists to-dos only.
func (h *handler) findTodo(ctx context.Context, p sdd.Principal, id int64) (sdd.Todo, error) {
	todos, err := h.o.Service.ListTodos(ctx, p, sdd.TodoFilter{})
	if err != nil {
		return sdd.Todo{}, err
	}
	if i := slices.IndexFunc(todos, func(t sdd.Todo) bool { return t.ID == id }); i >= 0 {
		return todos[i], nil
	}
	return sdd.Todo{}, sdd.NotFound("to-do T-%d", id)
}

func (h *handler) todoPage(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	d, err := h.todoData(p, r, 0)
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "todos.html", d)
	return nil
}

func (h *handler) todoItemPage(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	id, err := taskID(r.PathValue("id"))
	if err != nil {
		return sdd.ErrNotFound
	}
	d, err := h.todoData(p, r, int64(id))
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "todos.html", d)
	return nil
}

func (h *handler) todoDone(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.todoChange(p, w, r, h.o.Service.TickTodo)
}

func (h *handler) todoProblem(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.todoChange(p, w, r, h.o.Service.TodoProblem)
}

// todoChange posts the note of one to-do as p. A change made on the to-do's own
// page leads back to it, one made on the list to the list, at the item if it
// stays open.
func (h *handler) todoChange(p sdd.Principal, w http.ResponseWriter, r *http.Request, change func(context.Context, sdd.Principal, int64, string) (sdd.Todo, error)) error {
	n, err := taskID(r.PathValue("id"))
	if err != nil {
		return sdd.ErrNotFound
	}
	id := int64(n)
	// a textarea sends CRLF, which would count twice against the limit
	note := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("note"), "\r\n", "\n"))
	t, err := change(r.Context(), p, id, note)
	if err != nil {
		var one int64
		if r.PostFormValue("back") == todoURL(id) {
			one = id
		}
		d, derr := h.todoData(p, r, one)
		if derr != nil {
			return derr
		}
		return h.formFail(w, r, err, "todos.html", d)
	}
	to := "/todo"
	if t.State == sdd.TodoOpen {
		to += "#todo-" + strconv.FormatInt(id, 10)
	}
	http.Redirect(w, r, back(r, to), http.StatusSeeOther)
	return nil
}
