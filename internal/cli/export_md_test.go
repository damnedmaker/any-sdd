package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/cli"
	"github.com/damnedmaker/any-sdd/internal/client"
	"github.com/damnedmaker/any-sdd/internal/config"
	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// TestExportMarkdown runs over the local engine and over a server, as the
// comments and approvals are read differently from the any-rag push.
func TestExportMarkdown(t *testing.T) {
	for name, open := range map[string]func(*testing.T) *session{
		"local":  func(t *testing.T) *session { return newSession(t, "") },
		"remote": remoteSession,
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			s.mustRun("spec", "create", "alpha", "--title", "Alpha")
			s.stdin = "# Plan\n\nThe road.\n"
			s.mustRun("doc", "put", "alpha", "plan", "--file", "-")
			s.mustRun("spec", "update", "alpha", "--status", "review")
			s.mustRun("approve", "alpha", "--verdict", "reject", "--note", "too wide")
			s.mustRun("spec", "update", "alpha", "--status", "review")
			s.mustRun("approve", "alpha", "--verdict", "approve", "--note", "now fine")
			s.mustRun("task", "create", "alpha", "--title", "one")
			annotate(t, s)
			s.mustRun("todo", "add", "alpha", "--title", "Set the key", "--body", "run it", "--task", "T-1")

			dir := filepath.Join(t.TempDir(), "new", "out")
			if out := s.mustRun("export", dir); !strings.Contains(out, "exported 1 specs") {
				t.Fatalf("output %q", out)
			}
			read := func(name string) string {
				b, err := os.ReadFile(filepath.Join(dir, "alpha", name))
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			for file, want := range map[string][]string{
				"index.md": {"spec remark", "Which road?", "- south (chosen)", "On task T-1.",
					"reject by", "too wide", "approve by", "now fine",
					"## To-dos", "### To-do T-2 (open): Set the key", "Waiting: T-1", "run it",
					"- pull_request on T-1, claimed by ", ": https://example.com/pull/2", "- issue on the spec, claimed by "},
				"tasks/T-1.md": {"one", "task remark"},
				"tasks.md":     {"T-1 one"},
				"plan.md":      {"Plan"},
				// the put made cards; the approved text is in its own file
				"plan.published.md": {"The road."},
			} {
				got := read(file)
				for _, w := range want {
					if !strings.Contains(got, w) {
						t.Errorf("%s misses %q:\n%s", file, w, got)
					}
				}
			}
			// a remote server is the link base and the links name the tenant
			if url, ok := strings.CutPrefix(s.yaml[strings.Index(s.yaml, "\n")+1:], "remote: {url: '"); ok {
				want := "- Link: " + strings.TrimSuffix(url, "'}\n") + "/specs/S-1?tenant="
				if got := read("index.md"); !strings.Contains(got, want) {
					t.Errorf("index.md misses %q:\n%s", want, got)
				}
			}
			if i := read("index.md"); strings.Index(i, "too wide") > strings.LastIndex(i, "now fine") {
				t.Error("approvals are not oldest first")
			}
			if _, err := s.run("export", dir); cli.ExitCode(err) != cli.ExitUsage {
				t.Fatalf("export into a filled folder: %v", err)
			}
		})
	}
}

// annotate adds what the CLI has no command for: a comment on the spec and on
// T-1 and an answered question on T-1.
func annotate(t *testing.T, s *session) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cfg.yaml")
	if err := os.WriteFile(path, []byte(s.yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := config.Load(config.Options{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	var svc sdd.Service
	var p sdd.Principal
	if cfg.Remote.URL != "" {
		svc, p, err = client.Open(cfg)
	} else {
		var e *engine.Engine
		if e, err = engine.New(t.Context(), cfg, ""); err == nil {
			defer func() { _ = e.Close() }()
			svc, p = e, e.LocalPrincipal()
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	for target, body := range map[string]string{"alpha": "spec remark", "T-1": "task remark"} {
		if _, err := svc.AddComment(t.Context(), p, target, body); err != nil {
			t.Fatal(err)
		}
	}
	for target, in := range map[string]sdd.LinkInput{"alpha": {Kind: sdd.LinkIssue, URL: "https://example.com/issues/1"},
		"T-1": {Kind: sdd.LinkPullRequest, URL: "https://example.com/pull/2"}} {
		if _, err := svc.AddLink(t.Context(), p, target, in); err != nil {
			t.Fatal(err)
		}
	}
	d, err := svc.AddDecision(t.Context(), p, "T-1", sdd.DecisionInput{Question: "Which road?",
		Options: []string{"north", "south"}, Recommended: 0, Chosen: -1})
	if err != nil {
		t.Fatal(err)
	}
	south := 1
	if _, err := svc.Decide(t.Context(), p, d.ID, sdd.DecideInput{Chosen: &south}); err != nil {
		t.Fatal(err)
	}
}

func TestExportRefusesHostilePaths(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(parent, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for _, c := range [][2]string{
		{"..", "../index.md"}, {"a/b", "a/b/index.md"}, {"a", "a/../../evil.md"}, {"", "/index.md"},
		{"a", "a//index.md"}, {parent, parent + "/evil.md"}, {"link", "link/evil.md"},
	} {
		if err := cli.WriteExportFile(root, c[0], c[1], "x"); err == nil {
			t.Errorf("wrote %q of spec %q", c[1], c[0])
		}
	}
	if err := cli.WriteExportFile(root, "a", "a/index.md", "first"); err != nil {
		t.Fatal(err)
	}
	if err := cli.WriteExportFile(root, "a", "a/index.md", "second"); err == nil {
		t.Error("overwrote a file")
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 1 {
		t.Fatalf("outside the folder: %v %v", entries, err)
	}
}
