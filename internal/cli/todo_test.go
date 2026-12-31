package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func TestTodoCommands(t *testing.T) {
	for name, open := range map[string]func(*testing.T) *session{
		"local":  func(t *testing.T) *session { return newSession(t, "") },
		"remote": remoteSession,
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			s.mustRun("spec", "create", "alpha", "--title", "Alpha")
			s.mustRun("task", "create", "alpha", "--title", "one")
			out := s.mustRun("todo", "add", "alpha", "--title", "Set the key", "--body", "run it", "--task", "T-1")
			if !strings.Contains(out, "added to-do T-2") {
				t.Fatalf("add said %q", out)
			}
			s.mustRun("todo", "problem", "T-2", "--note", "no access")
			s.mustRun("todo", "done", "T-2")
			s.mustRun("todo", "reopen", "T-2", "--note", "still off")
			s.mustRun("todo", "withdraw", "T-2", "--note", "not needed")
			var got []sdd.Todo
			if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "todo", "list", "alpha", "--state", "withdrawn")), &got); err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Body != "run it" || got[0].Note != "no access\n\nstill off\n\nnot needed" || len(got[0].Tasks) != 1 {
				t.Fatalf("to-dos = %+v", got)
			}
		})
	}
}
