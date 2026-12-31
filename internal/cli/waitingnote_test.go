package cli_test

import (
	"strings"
	"testing"
)

func TestSpecWaitingNoteCommands(t *testing.T) {
	for name, open := range map[string]func(*testing.T) *session{
		"local":  func(t *testing.T) *session { return newSession(t, "") },
		"remote": remoteSession,
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			s.mustRun("spec", "create", "alpha", "--title", "Alpha")
			s.mustRun("spec", "update", "alpha", "--waiting", "live check", "--waiting-date", "2027-01-04")
			if out := s.mustRun("spec", "get", "alpha"); !strings.Contains(out, "waiting: live check (2027-01-04)\n") {
				t.Fatalf("get = %s", out)
			}
			s.mustRun("spec", "update", "alpha", "--waiting", "")
			if out := s.mustRun("spec", "get", "alpha"); strings.Contains(out, "waiting:") {
				t.Fatalf("after clear = %s", out)
			}
		})
	}
}
