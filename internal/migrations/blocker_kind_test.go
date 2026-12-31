package migrations

import (
	"database/sql"
	"testing"
)

func TestBlockerTasksBecomePlainTasks(t *testing.T) {
	for _, tc := range targets() {
		t.Run(tc.name, func(t *testing.T) {
			blocker := `INSERT INTO tasks (tenant_id, spec_id, title, kind, created_by) VALUES ('t', 1, 'k', 'blocker', 'u')`
			db := migrateAround(t, tc, 20, func(db *sql.DB) {
				for _, q := range []string{`INSERT INTO specs (tenant_id, name, title, status, created_by) VALUES ('t', 's', 'S', 'archived', 'u')`, blocker} {
					if _, err := db.Exec(q); err != nil {
						t.Fatal(err)
					}
				}
			})
			var kind string
			if err := db.QueryRow("SELECT kind FROM tasks").Scan(&kind); err != nil || kind != "task" {
				t.Errorf("kind of a former blocker = %q (%v)", kind, err)
			}
			if _, err := db.Exec(blocker); err == nil {
				t.Error("a new blocker task was accepted")
			}
		})
	}
}
