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
			_, down, _ := strings.Cut(string(body), "-- +goose Down")
			statement := false
			for _, line := range strings.Split(down, "\n") {
				line = strings.TrimSpace(line)
				statement = statement || line != "" && !strings.HasPrefix(line, "--")
			}
			if v > floor && !statement {
				t.Errorf("%s/%s: no Down section", driver, name)
			}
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
			step := func(want int64) func(int64, error) {
				return func(got int64, err error) {
					t.Helper()
					if err != nil || got != want {
						t.Fatalf("version = %d (%v), want %d", got, err, want)
					}
				}
			}
			step(99999)(up(t.Context(), db, tc.driver, fsys))
			for _, q := range []string{
				`INSERT INTO specs (tenant_id, name, title, created_by) VALUES ('t', 's', 'S', 'u')`,
				`INSERT INTO tasks (tenant_id, spec_id, title, created_by) VALUES ('t', 1, 'k', 'u')`,
			} {
				if _, err := db.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := down(t.Context(), db, tc.driver, fsys, floor-1); err == nil {
				t.Error("going below the floor must be refused")
			}
			if _, err := down(t.Context(), db, tc.driver, embedded(t, tc.driver), floor); err == nil {
				t.Error("a database newer than the binary must be refused")
			}
			step(floor)(down(t.Context(), db, tc.driver, fsys, floor))
			if _, err := db.Exec("SELECT fixture FROM specs"); err == nil {
				t.Error("column of the reverted migration is still there")
			}
			step(99999)(up(t.Context(), db, tc.driver, fsys))
			var title, fixture string
			err := db.QueryRow("SELECT k.title, s.fixture FROM tasks k JOIN specs s ON s.id = k.spec_id").Scan(&title, &fixture)
			if err != nil || title != "k" || fixture != "" {
				t.Errorf("rows after up, down, up: %q %q (%v)", title, fixture, err)
			}
		})
	}
}
