package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// TestToDosTakeTaskNumbers migrates to version 19, stores to-dos whose ids
// overlap the new numbers, then applies the rest.
func TestToDosTakeTaskNumbers(t *testing.T) {
	for _, tc := range targets() {
		t.Run(tc.name, func(t *testing.T) {
			db := migrateAround(t, tc, 19, func(db *sql.DB) {
				for _, q := range []string{
					`INSERT INTO specs (tenant_id, name, title, created_by) VALUES ('t', 's', 'S', 'u')`,
					`INSERT INTO tasks (tenant_id, spec_id, title, created_by) VALUES ('t', 1, 'k', 'u')`,
					`INSERT INTO todos (tenant_id, spec_id, title, body, created_by) VALUES ('t', 1, 'one', 'b', 'u')`,
					`INSERT INTO todos (tenant_id, spec_id, title, body, created_by) VALUES ('t', 1, 'two', 'b', 'u')`,
					`INSERT INTO events (tenant_id, spec_id, entity_type, entity_id, kind, actor, detail) VALUES ('t', 1, 'spec', 1, 'todo', 'u', '{"op":"problem","todo":"2"}')`,
					`INSERT INTO events (tenant_id, spec_id, entity_type, entity_id, kind, actor, detail) VALUES ('t', 1, 'spec', 1, 'decision', 'u', '{"op":"ready","unblocked_by":"to-do 1"}')`,
				} {
					if _, err := db.Exec(q); err != nil {
						t.Fatal(err)
					}
				}
			})
			// events name the to-do of the same title, whatever its number is now
			match := func(step, prefix, byPrefix string) {
				t.Helper()
				for _, c := range []struct{ title, kind, want string }{
					{"two", "todo", `"` + prefix},
					{"one", "decision", `"to-do ` + byPrefix},
				} {
					var id, detail string
					err := db.QueryRow(`SELECT CAST(id AS TEXT) FROM todos WHERE title = '` + c.title + `'`).Scan(&id)
					if err == nil {
						err = db.QueryRow(`SELECT detail FROM events WHERE kind = '` + c.kind + `'`).Scan(&detail)
					}
					if want := c.want + id + `"`; err != nil || !strings.Contains(detail, want) {
						t.Errorf("%s: %s event = %q (%v), want %s", step, c.kind, detail, err, want)
					}
				}
			}
			match("up", "T-", "T-")
			var ids string
			if err := db.QueryRow(`SELECT CAST(MIN(id) AS TEXT) || ' ' || CAST(MAX(id) AS TEXT) FROM todos`).Scan(&ids); err != nil || ids != "2 3" {
				t.Errorf("to-do ids = %q (%v), want 2 3", ids, err)
			}
			var next int
			err := db.QueryRow(`INSERT INTO tasks (tenant_id, spec_id, title, created_by) VALUES ('t', 1, 'after', 'u') RETURNING id`).Scan(&next)
			if err != nil || next != 4 {
				t.Errorf("next task = %d (%v), want 4", next, err)
			}
			fsys := embedded(t, tc.driver)
			if _, err := down(t.Context(), db, tc.driver, fsys, 19); err != nil {
				t.Fatal(err)
			}
			match("down", "", "")
			if _, err := up(t.Context(), db, tc.driver, fsys); err != nil {
				t.Fatal(err)
			}
			match("up again", "T-", "T-")
		})
	}
}
