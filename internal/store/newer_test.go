package store_test

import (
	"bytes"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/config"
	"github.com/szymonrychu/any-sdd/internal/migrations"
	"github.com/szymonrychu/any-sdd/internal/store"
)

func TestOpenRefusesNewerDatabase(t *testing.T) {
	const marker = "placeholder-marker"
	for _, tc := range []struct {
		driver, sqlDriver, url string
	}{
		{"sqlite", "sqlite", "file:" + filepath.Join(t.TempDir(), marker+".db")},
		{"postgres", "pgx", os.Getenv("ANY_SDD_TEST_POSTGRES_URL")},
	} {
		t.Run(tc.driver, func(t *testing.T) {
			if tc.url == "" {
				t.Skip("ANY_SDD_TEST_POSTGRES_URL not set; Postgres is proven in CI")
			}
			d := config.Database{Driver: tc.driver, URL: tc.url}
			s, err := store.Open(t.Context(), d)
			if err != nil {
				t.Fatal(err)
			}
			latest := s.Version()
			_ = s.Close()
			db, err := sql.Open(tc.sqlDriver, tc.url)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			if _, err := db.Exec("INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true)"); err != nil {
				t.Fatal(err)
			}
			// the Postgres database is shared with other tests
			defer func() { _, _ = db.Exec("DELETE FROM goose_db_version WHERE version_id = 99999") }()

			_, err = store.Open(t.Context(), d)
			if err == nil {
				t.Fatal("a newer database must be refused")
			}
			newest, lerr := migrations.Latest(migrations.Driver(tc.driver))
			if lerr != nil || newest != latest {
				t.Fatalf("latest = %d (%v), opened at %d", newest, lerr, latest)
			}
			for _, want := range []string{"version 99999", fmt.Sprintf("version %d,", latest), "unsafe_allow_newer_schema"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
			for _, secret := range []string{tc.url, marker} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error %q holds the database URL", err)
				}
			}

			d.UnsafeAllowNewerSchema = true
			var logged bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
			defer slog.SetDefault(old)
			s, err = store.Open(t.Context(), d)
			if err != nil {
				t.Fatalf("with the unsafe flag: %v", err)
			}
			if got := s.Version(); got != 99999 {
				t.Errorf("version = %d, want 99999", got)
			}
			_ = s.Close()
			for _, want := range []string{"level=WARN", "database_version=99999", fmt.Sprintf("known_version=%d", latest)} {
				if !strings.Contains(logged.String(), want) {
					t.Errorf("log %q lacks %q", logged.String(), want)
				}
			}
		})
	}
}
