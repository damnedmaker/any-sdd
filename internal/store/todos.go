package store

import (
	"context"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

const todoSelect = `SELECT d.id, s.name, d.title, d.body, d.state, d.note, d.tasks, d.created_by, d.created_at, d.done_by, d.done_at
	FROM todos d JOIN specs s ON s.tenant_id = d.tenant_id AND s.id = d.spec_id WHERE d.tenant_id = ?`

func scanTodo(r scanner) (sdd.Todo, error) {
	var d sdd.Todo
	var tasks []int
	err := r.Scan(&d.ID, &d.Spec, &d.Title, &d.Body, &d.State, &d.Note, intList{&tasks}, &d.CreatedBy, ts{&d.CreatedAt}, &d.DoneBy, nullTS{&d.DoneAt})
	for _, id := range tasks {
		d.Tasks = append(d.Tasks, sdd.Ref{Type: sdd.NodeTask, ID: int64(id)})
	}
	return d, err
}

// InsertTodo adds an open to-do to spec.
func (tx *Tx) InsertTodo(ctx context.Context, t sdd.TenantID, spec sdd.SpecID, in sdd.TodoInput, by string) (sdd.Todo, error) {
	var tasks []int
	for _, r := range in.Tasks {
		tasks = append(tasks, int(r.ID))
	}
	id, err := tx.todoNumber(ctx)
	if err != nil {
		return sdd.Todo{}, err
	}
	if _, err = tx.exec(ctx, `INSERT INTO todos (id, tenant_id, spec_id, title, body, tasks, created_by) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, t, spec, in.Title, in.Body, intList{&tasks}, by); err != nil {
		return sdd.Todo{}, err
	}
	return tx.GetTodo(ctx, t, id)
}

// todoNumber draws the id of a new to-do from the counter of the task ids, so
// a T-number is one or the other.
func (tx *Tx) todoNumber(ctx context.Context) (int64, error) {
	if !tx.pg {
		return tx.sqliteTaskCounter(ctx, 1)
	}
	var id int64
	return id, tx.row(ctx, `SELECT nextval('tasks_id_seq')`).Scan(&id)
}

// sqliteTaskCounter moves the SQLite counter of the task ids past every to-do,
// then take numbers further, and returns it.
func (tx *Tx) sqliteTaskCounter(ctx context.Context, take int) (int64, error) {
	if _, err := tx.exec(ctx, `INSERT INTO sqlite_sequence (name, seq) SELECT 'tasks', 0
		WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'tasks')`); err != nil {
		return 0, err
	}
	var n int64
	err := tx.row(ctx, `UPDATE sqlite_sequence SET seq = MAX(seq, (SELECT COALESCE(MAX(id), 0) FROM todos)) + ?
		WHERE name = 'tasks' RETURNING seq`, take).Scan(&n)
	return n, err
}

// GetTodo returns the to-do with id, else sdd.ErrNotFound.
func (tx *Tx) GetTodo(ctx context.Context, t sdd.TenantID, id int64) (sdd.Todo, error) {
	d, err := scanTodo(tx.row(ctx, todoSelect+` AND d.id = ?`, t, id))
	return d, notFound(err, sdd.NotFound("to-do T-%d", id))
}

// ListTodos returns the to-dos of spec (0 for all) in state ("" for any), by
// the rank of their spec, oldest first within one. Open to-dos of an archived
// spec are left out when state is open: nobody can tick or withdraw them.
func (tx *Tx) ListTodos(ctx context.Context, t sdd.TenantID, spec sdd.SpecID, state sdd.TodoState) ([]sdd.Todo, error) {
	return collect(ctx, tx, scanTodo, todoSelect+` AND (? = 0 OR d.spec_id = ?) AND (? = '' OR d.state = ?)
		AND (? <> 'open' OR s.status <> 'archived') ORDER BY s.priority, s.id, d.id`,
		t, spec, spec, state, state, state)
}

// SetTodo stores the state and note of a to-do. doneBy and the time are kept
// for the state done only.
func (tx *Tx) SetTodo(ctx context.Context, t sdd.TenantID, id int64, state sdd.TodoState, note, doneBy string) error {
	doneAt := "NULL"
	if state == sdd.TodoDone {
		doneAt = "{now}"
	}
	_, err := tx.exec(ctx, `UPDATE todos SET state = ?, note = ?, done_by = ?, done_at = `+doneAt+` WHERE tenant_id = ? AND id = ?`,
		state, note, doneBy, t, id)
	return err
}
