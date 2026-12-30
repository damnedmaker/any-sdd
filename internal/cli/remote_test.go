package cli_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/api"
	"github.com/damnedmaker/any-sdd/internal/cli"
	"github.com/damnedmaker/any-sdd/internal/client"
	"github.com/damnedmaker/any-sdd/internal/config"
	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// remoteSession serves a real engine through the api and returns a session
// whose CLI proxies to it through the real client.
func remoteSession(t *testing.T) *session {
	t.Helper()
	server := newSession(t, "")
	path := filepath.Join(t.TempDir(), "server.yaml")
	if err := os.WriteFile(path, []byte(server.yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := config.Load(config.Options{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	e, err := engine.New(context.Background(), cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	ts := httptest.NewServer(api.New(api.Options{Service: e, Auth: api.Local(e.LocalPrincipal())}).Handler())
	t.Cleanup(ts.Close)
	s := newSession(t, "remote: {url: '"+ts.URL+"'}\n")
	s.opts = []cli.RootOption{cli.WithRemote(client.Open)}
	return s
}

func TestRemoteSpecListAgainstServer(t *testing.T) {
	s := remoteSession(t)
	s.mustRun("spec", "create", "alpha", "--title", "Alpha")
	if out := s.mustRun("spec", "list"); !strings.Contains(out, "alpha") {
		t.Fatalf("list %q", out)
	}
	if _, err := s.run("spec", "create", "alpha", "--title", "Again"); !errors.Is(err, sdd.ErrExists) {
		t.Fatalf("duplicate create err %v", err)
	}
	if _, err := s.run("spec", "get", "missing"); !errors.Is(err, sdd.ErrNotFound) {
		t.Fatalf("missing get err %v", err)
	}
}

func TestRemoteDocGetContentsAndCard(t *testing.T) {
	s := remoteSession(t)
	s.mustRun("spec", "create", "alpha", "--title", "A")
	s.stdin = "# Runbook\n\n## Deploy\n\nx\n"
	s.mustRun("doc", "put", "alpha", "runbook", "--file", "-")
	fields := strings.Fields(s.mustRun("doc", "get", "alpha", "runbook", "--toc"))
	if len(fields) != 8 || fields[7] != "Deploy" {
		t.Fatalf("toc %q", fields)
	}
	if out := s.mustRun("doc", "get", "alpha", "runbook", "--card", fields[4]); out != "## Deploy\n\nx\n" {
		t.Fatalf("card %q", out)
	}
}
