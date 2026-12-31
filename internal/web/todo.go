package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// registerTodos adds the User ToDo page: what only a person can do.
func registerTodos(page pageRegistrar) {
	page("GET /todo", (*handler).todoPage)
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

// todoData lists the open to-dos in the order of the service.
func (h *handler) todoData(p sdd.Principal, r *http.Request) (map[string]any, error) {
	todos, err := h.o.Service.ListTodos(r.Context(), p, sdd.TodoFilter{State: sdd.TodoOpen})
	if err != nil {
		return nil, err
	}
	return map[string]any{"Title": "User ToDo", "Subject": p.Subject, "Todos": todos}, nil
}

func (h *handler) todoPage(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	d, err := h.todoData(p, r)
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

// todoChange posts the note of one to-do as p. An item that stays open is
// where the answer leads back to.
func (h *handler) todoChange(p sdd.Principal, w http.ResponseWriter, r *http.Request, change func(context.Context, sdd.Principal, int64, string) (sdd.Todo, error)) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return sdd.ErrNotFound
	}
	// a textarea sends CRLF, which would count twice against the limit
	note := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("note"), "\r\n", "\n"))
	t, err := change(r.Context(), p, id, note)
	if err != nil {
		d, derr := h.todoData(p, r)
		if derr != nil {
			return derr
		}
		return h.formFail(w, r, err, "todos.html", d)
	}
	to := "/todo"
	if t.State == sdd.TodoOpen {
		to += "#todo-" + strconv.FormatInt(id, 10)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
	return nil
}
