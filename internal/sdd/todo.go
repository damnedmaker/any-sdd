package sdd

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// TodoState is the state of a to-do.
type TodoState string

// To-do states.
const (
	TodoOpen      TodoState = "open"
	TodoDone      TodoState = "done"
	TodoWithdrawn TodoState = "withdrawn"
)

// TodoStates lists every TodoState.
var TodoStates = []TodoState{TodoOpen, TodoDone, TodoWithdrawn}

// Todo is something only a person can do for a spec. Body holds the
// instructions, Tasks are the tasks of the spec that wait for it, and Note
// collects what was said when it was changed. ID is the n of its T-n, a number
// no task has.
type Todo struct {
	ID        int64      `json:"id"`
	Spec      string     `json:"spec"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	State     TodoState  `json:"state"`
	Note      string     `json:"note,omitempty"`
	Tasks     []Ref      `json:"tasks,omitempty"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	DoneBy    string     `json:"done_by,omitempty"` // display name of the person
	DoneAt    *time.Time `json:"done_at,omitempty"`
	URL       string     `json:"url,omitempty"` // page in the web UI
}

// Ref is the T-n of the to-do.
func (t Todo) Ref() Ref { return Ref{Type: NodeTask, ID: t.ID} }

// SpecTodo names an open to-do on its spec.
type SpecTodo struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// TodoInput is the to-do to add.
type TodoInput struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Tasks []Ref  `json:"tasks,omitempty"`
}

// TodoFilter selects to-dos; an empty field selects all.
type TodoFilter struct {
	Spec  string
	State TodoState
}

// Validate requires a title and instructions.
func (in TodoInput) Validate() error {
	if err := runesBetween("title", strings.TrimSpace(in.Title), 1, 200); err != nil {
		return err
	}
	if len(in.Body) > MaxBody || strings.TrimSpace(in.Body) == "" {
		return invalid("body must hold the instructions, at most %d bytes", MaxBody)
	}
	return nil
}

// Validate refuses an unknown state.
func (f TodoFilter) Validate() error {
	if f.State != "" && !slices.Contains(TodoStates, f.State) {
		return invalid("to-do state %q, want one of %v", f.State, TodoStates)
	}
	return nil
}

// ValidTodoNote checks the note or reason of a change to a to-do.
func ValidTodoNote(note string, required bool) error {
	if !required && note == "" {
		return nil
	}
	return runesBetween("note", strings.TrimSpace(note), 1, 2000)
}

// The ErrForbidden of a to-do change the caller may not make. Frontends show
// their text, so return them as they are.
var (
	ErrTodoAgent  = fmt.Errorf("%w: an agent adds or reopens a to-do only on a spec it has started a task of", ErrForbidden)
	ErrTodoPerson = fmt.Errorf("%w: only a person ticks a to-do or reports a problem with it, in the web page or their own command line", ErrForbidden)
)
