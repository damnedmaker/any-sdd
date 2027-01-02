package skills_test

import (
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/skills"
)

// Clients cut server instructions after about 2,100 characters, and load one
// copy for every any-sdd server they connect to, so the text stays well below.
func TestInstructionsFitTheClientLimit(t *testing.T) {
	got := skills.Instructions("https://spec-driven-development.internal.example.com", true)
	t.Logf("instructions %d characters, full skill %d", len(got), len(skills.Text()))
	if len(got) >= 1100 {
		t.Errorf("instructions are %d characters, want under 1100", len(got))
	}
	if !strings.Contains(got, "?tenant=<tenant>") {
		t.Errorf("instructions lack the tenant of the review page:\n%s", got)
	}
}
