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
			for q, want := range map[string]string{
				`SELECT CAST(id AS TEXT) FROM todos WHERE title = 'one'`: "2",
				`SELECT CAST(id AS TEXT) FROM todos WHERE title = 'two'`: "3",
				`SELECT detail FROM events WHERE kind = 'todo'`:          `"T-3"`,
				`SELECT detail FROM events WHERE kind = 'decision'`:      `"to-do T-2"`,
			} {
				var got string
				if err := db.QueryRow(q).Scan(&got); err != nil || !strings.Contains(got, want) {
					t.Errorf("%s = %q (%v), want %s", q, got, err, want)
				}
			}
			var next int
			err := db.QueryRow(`INSERT INTO tasks (tenant_id, spec_id, title, created_by) VALUES ('t', 1, 'after', 'u') RETURNING id`).Scan(&next)
			if err != nil || next != 4 {
				t.Errorf("next task = %d (%v), want 4", next, err)
			}
		})
	}
}
