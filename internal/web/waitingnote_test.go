package web_test

import (
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func TestBoardCardAndSpecPageShowTheWaitingNote(t *testing.T) {
	want := `<p class="muted">Waiting: live check (2027-01-04)</p>`
	for status, shown := range map[sdd.SpecStatus]bool{sdd.SpecInProgress: true, sdd.SpecDone: false} {
		spec := sdd.Spec{ID: 1, Name: "s", Status: status, Waiting: "live check", WaitingDate: "2027-01-04"}
		base := start(t, &attentionService{boardService: boardService{specs: []sdd.Spec{spec}}, spec: spec}, local())
		for _, page := range []string{"/", "/specs/s"} {
			_, body := get(t, base+page)
			if strings.Contains(body, want) != shown || page == "/" && strings.Contains(body, `class="qmark`) {
				t.Errorf("%s %s:\n%s", status, page, body)
			}
		}
	}
}
