package cli_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/cli"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

func TestAdminMoveSpecDryRunThenMove(t *testing.T) {
	src := seeded(t)
	read := func(s *session) string {
		return s.mustRun("spec", "get", "alpha", "-o", "json") + s.mustRun("task", "list", "-o", "json")
	}
	history := func(s *session) (evs []sdd.Event) {
		if err := json.Unmarshal([]byte(s.mustRun("history", "-o", "json")), &evs); err != nil {
			t.Fatal(err)
		}
		return evs
	}
	before, events := read(src), history(src)
	if out := src.mustRun("admin", "move-spec", "S-1", "--to", "acme", "--dry-run"); !strings.Contains(out, "dry run, would move S-1 alpha from tenant default to acme") || !strings.Contains(out, "tasks            1\n") {
		t.Fatalf("dry run printed %q", out)
	}
	if after := read(src); after != before || !reflect.DeepEqual(history(src), events) {
		t.Fatalf("the dry run changed\n%s\nto\n%s", before, after)
	}
	if out := src.mustRun("admin", "move-spec", "alpha", "--to", "acme"); !strings.Contains(out, "\nmoved S-1 alpha") {
		t.Fatalf("move printed %q", out)
	}
	if _, err := src.run("spec", "get", "alpha"); !errors.Is(err, sdd.ErrNotFound) {
		t.Fatalf("old tenant: err %v", err)
	}
	dst := &session{t: t, yaml: src.yaml + "tenancy: {default_tenant: acme}\n"}
	if after := read(dst); after != before {
		t.Fatalf("moved spec reads\n%s\nwas\n%s", after, before)
	}
	evs := history(dst)
	last := evs[len(evs)-1]
	if !reflect.DeepEqual(evs[:len(evs)-1], events) || last.Kind != sdd.EvSpecMoved || last.Detail[sdd.DetailFromTenant] != "default" {
		t.Fatalf("history %v, want %v and the move", evs, events)
	}
}

func TestAdminMoveSpecRefusals(t *testing.T) {
	s := newSession(t, "database: {url: 'file:"+filepath.Join(t.TempDir(), "x.db")+"'}\ntenancy: {tenants: [{name: default, groups: [a]}, {name: acme, groups: [b]}]}\n")
	s.mustRun("spec", "create", "alpha", "--title", "Alpha")
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"no target":         {nil, "--to is required"},
		"undeclared tenant": {[]string{"--to", "acmee"}, "not in tenancy.tenants"},
		"bad tenant name":   {[]string{"--to", "../x"}, "--to: "},
		"same tenant":       {[]string{"--to", "default"}, "already in tenant default"},
		"file of a tenant":  {[]string{"--to", "default", "--tenant", "acme"}, "holds no other tenant"},
	} {
		if _, err := s.run(append([]string{"admin", "move-spec", "alpha"}, tc.args...)...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err %v, want %q", name, err, tc.want)
		}
	}
	if _, err := s.run("admin", "move-spec", "alpha"); cli.ExitCode(err) != cli.ExitUsage {
		t.Errorf("err %v is not a usage error", err)
	}
	s.mustRun("admin", "move-spec", "alpha", "--to", "feed", "--allow-undeclared-tenant")
}
