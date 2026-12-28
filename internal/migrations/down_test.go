package migrations

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func embedded(t *testing.T, driver Driver) fs.FS {
	t.Helper()
	sub, err := fs.Sub(files, string(driver))
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

// hasDown reports whether a migration has a statement in its Down section.
func hasDown(body string) bool {
	_, down, _ := strings.Cut(body, "-- +goose Down")
	for _, line := range strings.Split(down, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "--") {
			return true
		}
	}
	return false
}

func TestEveryNewMigrationHasDown(t *testing.T) {
	for _, driver := range []Driver{SQLite, Postgres} {
		fsys := embedded(t, driver)
		names, err := fs.Glob(fsys, "*.sql")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			v, err := version(name)
			if err != nil {
				t.Fatal(err)
			}
			body, err := fs.ReadFile(fsys, name)
			if err != nil {
				t.Fatal(err)
			}
			if v > floor && !hasDown(string(body)) {
				t.Errorf("%s/%s: no Down section", driver, name)
			}
		}
	}
	for _, body := range []string{"-- +goose Up\nSELECT 1;\n", "-- +goose Up\nSELECT 1;\n-- +goose Down\n-- nothing\n"} {
		if hasDown(body) {
			t.Errorf("hasDown(%q) = true", body)
		}
	}
}

// withFixture is the embedded migrations plus a last one with a Down, so there
// is something to revert whatever the newest real migration is.
func withFixture(t *testing.T, driver Driver) fs.FS {
	t.Helper()
	out := fstest.MapFS{"99999_fixture.sql": {Data: []byte(
		"-- +goose Up\nALTER TABLE specs ADD COLUMN fixture TEXT NOT NULL DEFAULT '';\n" +
			"-- +goose Down\nALTER TABLE specs DROP COLUMN fixture;\n")}}
	sub := embedded(t, driver)
	names, err := fs.Glob(sub, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		body, err := fs.ReadFile(sub, name)
		if err != nil {
			t.Fatal(err)
		}
		out[name] = &fstest.MapFile{Data: body}
	}
	return out
}

func TestUpDownUpKeepsRows(t *testing.T) {
	for _, tc := range targets() {
		t.Run(tc.name, func(t *testing.T) {
			db := tc.open(t)
			t.Cleanup(func() { _ = db.Close() })
			fsys := withFixture(t, tc.driver)
			if v, err := up(t.Context(), db, tc.driver, fsys); err != nil || v != 99999 {
				t.Fatalf("up = %d (%v)", v, err)
			}
			for _, q := range []string{
				`INSERT INTO specs (tenant_id, name, title, created_by) VALUES ('t', 's', 'S', 'u')`,
				`INSERT INTO tasks (tenant_id, spec_id, title, created_by) VALUES ('t', 1, 'k', 'u')`,
				`INSERT INTO approvals (tenant_id, spec_id, verdict, note, by_subject, by_name, versions) VALUES ('t', 1, 'approve', 'n', 'u', 'U', '{}')`,
				`INSERT INTO decisions (tenant_id, spec_id, question, options, recommended, chosen, note, decided_by, decided_name, created_by) VALUES ('t', 1, 'q', '[]', -1, 0, '', 'u', 'U', 'u')`,
			} {
				if _, err := db.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			refused := func(name string, fsys fs.FS, target int64) {
				t.Helper()
				if _, err := down(t.Context(), db, tc.driver, fsys, target); err == nil {
					t.Errorf("%s must be refused", name)
				}
			}
			refused("a target below the floor", fsys, floor-1)
			refused("a target above the newest migration", embedded(t, tc.driver), 99999)
			refused("a database newer than the binary", embedded(t, tc.driver), floor)
			if v, err := down(t.Context(), db, tc.driver, fsys, floor); err != nil || v != floor {
				t.Fatalf("down = %d (%v)", v, err)
			}
			refused("a target above the database", fsys, 99999)
			if _, err := db.Exec("SELECT fixture FROM specs"); err == nil {
				t.Error("column of the reverted migration is still there")
			}
			if v, err := up(t.Context(), db, tc.driver, fsys); err != nil || v != 99999 {
				t.Fatalf("up again = %d (%v)", v, err)
			}
			var title, fixture string
			err := db.QueryRow("SELECT k.title, s.fixture FROM tasks k JOIN specs s ON s.id = k.spec_id").Scan(&title, &fixture)
			if err != nil || title != "k" || fixture != "" {
				t.Errorf("rows after up, down, up: %q %q (%v)", title, fixture, err)
			}
			// the rows stay, their names are gone with the reverted columns
			for _, q := range []string{`SELECT by_subject, by_name FROM approvals`, `SELECT decided_by, decided_name FROM decisions`} {
				var by, name string
				if err := db.QueryRow(q).Scan(&by, &name); err != nil || by != "u" || name != "" {
					t.Errorf("%s after up, down, up: %q %q (%v)", q, by, name, err)
				}
			}
		})
	}
}
