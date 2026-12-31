package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/damnedmaker/any-sdd/internal/sdd"
	"github.com/damnedmaker/any-sdd/internal/store"
)

func todoEvent(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec, t sdd.Todo, op, note string) error {
	detail := map[string]string{"todo": t.Ref().String(), "op": op}
	if note != "" {
		detail["note"] = note
	}
	return event(ctx, tx, p, s, sdd.EvTodo, detail)
}

// mayAddTodo lets a person, and an agent that started a task of s, put an item
// on the person's list.
func mayAddTodo(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec) error {
	err := agentOwns(ctx, tx, p, s)
	if errors.Is(err, sdd.ErrForbidden) {
		err = sdd.ErrTodoAgent
	}
	return err
}

// AddTodo adds a to-do to the spec of ref, a spec or one of its tasks. It is no
// part of what was approved, so the spec's status stays.
func (e *Engine) AddTodo(ctx context.Context, p sdd.Principal, ref string, in sdd.TodoInput) (d sdd.Todo, err error) {
	if err = e.allow(p, sdd.RoleWrite); err != nil {
		return d, err
	}
	if err = in.Validate(); err != nil {
		return d, err
	}
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, _, _, err := target(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		if s, err = writableSpec(ctx, tx, p.TenantID, s.Name); err != nil {
			return err
		}
		if err := mayAddTodo(ctx, tx, p, s); err != nil {
			return err
		}
		for _, r := range in.Tasks {
			if r.Type != sdd.NodeTask {
				return fmt.Errorf("%w: %s is not a task", sdd.ErrInvalid, r)
			}
			t, err := tx.GetTask(ctx, p.TenantID, sdd.TaskID(r.ID))
			if err != nil {
				return err
			}
			if t.Spec != s.Name {
				return fmt.Errorf("%w: task %s belongs to spec %s, not %s", sdd.ErrInvalid, r, t.Spec, s.Name)
			}
		}
		if d, err = tx.InsertTodo(ctx, p.TenantID, s.ID, in, p.Subject); err != nil {
			return err
		}
		return todoEvent(ctx, tx, p, s, d, "added", "")
	})
	if err == nil {
		d = e.withTodoURL(p.TenantID, d)
	}
	return d, err
}

// ListTodos returns to-dos in the order of the specs' ranks, oldest first
// within a spec.
func (e *Engine) ListTodos(ctx context.Context, p sdd.Principal, f sdd.TodoFilter) (out []sdd.Todo, err error) {
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
		if err := f.Validate(); err != nil {
			return err
		}
		var id sdd.SpecID
		if f.Spec != "" {
			s, err := spec(ctx, tx, p.TenantID, f.Spec)
			if err != nil {
				return err
			}
			id = s.ID
		}
		out, err = tx.ListTodos(ctx, p.TenantID, id, f.State)
		for i := range out {
			out[i] = e.withTodoURL(p.TenantID, out[i])
		}
		return err
	})
	return out, err
}

// todoChange is one change of an existing to-do.
type todoChange struct {
	op       string
	from     []sdd.TodoState
	to       sdd.TodoState
	required bool // a note is required
	allowed  func(context.Context, *store.Tx, sdd.Principal, sdd.Spec) error
}

func personOnly(_ context.Context, _ *store.Tx, p sdd.Principal, _ sdd.Spec) error {
	if p.Agent != "" {
		return sdd.ErrTodoPerson
	}
	return nil
}

func anyWriter(context.Context, *store.Tx, sdd.Principal, sdd.Spec) error { return nil }

// TickTodo marks a to-do done; only a person may.
func (e *Engine) TickTodo(ctx context.Context, p sdd.Principal, id int64, note string) (sdd.Todo, error) {
	return e.changeTodo(ctx, p, id, note, todoChange{op: "done", from: []sdd.TodoState{sdd.TodoOpen}, to: sdd.TodoDone, allowed: personOnly})
}

// TodoProblem records why a person cannot do a to-do, which stays open.
func (e *Engine) TodoProblem(ctx context.Context, p sdd.Principal, id int64, note string) (sdd.Todo, error) {
	return e.changeTodo(ctx, p, id, note, todoChange{op: sdd.OpTodoProblem, from: []sdd.TodoState{sdd.TodoOpen}, to: sdd.TodoOpen, required: true, allowed: personOnly})
}

// WithdrawTodo takes an open to-do off the list.
func (e *Engine) WithdrawTodo(ctx context.Context, p sdd.Principal, id int64, reason string) (sdd.Todo, error) {
	return e.changeTodo(ctx, p, id, reason, todoChange{op: "withdrawn", from: []sdd.TodoState{sdd.TodoOpen}, to: sdd.TodoWithdrawn, required: true, allowed: anyWriter})
}

// ReopenTodo returns a done or withdrawn to-do to the list.
func (e *Engine) ReopenTodo(ctx context.Context, p sdd.Principal, id int64, reason string) (sdd.Todo, error) {
	return e.changeTodo(ctx, p, id, reason, todoChange{op: "reopened", from: []sdd.TodoState{sdd.TodoDone, sdd.TodoWithdrawn}, to: sdd.TodoOpen, required: true, allowed: mayAddTodo})
}

func (e *Engine) changeTodo(ctx context.Context, p sdd.Principal, id int64, note string, c todoChange) (d sdd.Todo, err error) {
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		if err := sdd.ValidTodoNote(note, c.required); err != nil {
			return err
		}
		if d, err = tx.GetTodo(ctx, p.TenantID, id); err != nil {
			return err
		}
		s, err := writableSpec(ctx, tx, p.TenantID, d.Spec)
		if err != nil {
			return err
		}
		if err := c.allowed(ctx, tx, p, s); err != nil {
			return err
		}
		// read again under the lock: two changes would both see the old state
		if d, err = tx.GetTodo(ctx, p.TenantID, id); err != nil {
			return err
		}
		if !slices.Contains(c.from, d.State) {
			return fmt.Errorf("%w: to-do %s is %s", sdd.ErrConflict, d.Ref(), d.State)
		}
		doneBy := ""
		if c.to == sdd.TodoDone {
			doneBy = p.Who()
		}
		if err := tx.SetTodo(ctx, p.TenantID, id, c.to, appendNote(d.Note, note), doneBy); err != nil {
			return err
		}
		if d, err = tx.GetTodo(ctx, p.TenantID, id); err != nil {
			return err
		}
		if err := todoEvent(ctx, tx, p, s, d, c.op, note); err != nil || c.to == sdd.TodoOpen {
			return err
		}
		return readyAfterTodo(ctx, tx, p, s, d)
	})
	if err == nil {
		d = e.withTodoURL(p.TenantID, d)
	}
	return d, err
}

// readyAfterTodo records the ready event when closing to-do t left an
// approved or in_progress spec with no open to-do and no open question. As in
// freeing, it names no agent: a withdrawing agent is often the one to wake.
func readyAfterTodo(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec, t sdd.Todo) error {
	if s.Status != sdd.SpecApproved && s.Status != sdd.SpecInProgress {
		return nil
	}
	tr, err := loadTree(ctx, tx, p.TenantID, s)
	if err != nil || len(tr.todos) > 0 || openDecisions(tr.decisions) > 0 {
		return err
	}
	p.Agent, p.Session = "", ""
	return event(ctx, tx, p, s, sdd.EvDecision, map[string]string{"op": sdd.OpReady, sdd.DetailUnblockedBy: "to-do " + t.Ref().String()})
}

// appendNote puts added below old. Unlike keepNote it never refuses: a to-do
// whose note is full loses its oldest text, which the events still hold.
func appendNote(old, added string) string {
	switch {
	case added == "" || added == old:
		return old
	case old == "":
		return added
	}
	r := []rune(old + "\n\n" + added)
	return string(r[max(0, len(r)-8000):])
}
