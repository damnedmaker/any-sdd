package notify

import (
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func TestADueWaitingDateWakesTheSubscriber(t *testing.T) {
	r := newRig(t)
	r.spec("alpha")
	r.toReview("alpha")
	r.toInProgress("alpha")
	r.subscribe("alpha", "kagent/x", sdd.LevelWork)
	text, date := "live check", "2000-01-01"
	must(r.e.UpdateSpec(t.Context(), owner, "alpha", sdd.SpecPatch{Waiting: &text, WaitingDate: &date}))
	for range 2 {
		if err := r.n.Pass(t.Context(), owner.TenantID); err != nil {
			t.Fatal(err)
		}
	}
	calls := r.agents.got()
	if len(calls) != 1 || !strings.Contains(calls[0].Text, `reason="waiting date"`) || !strings.Contains(calls[0].Text, "waiting=live check") {
		t.Fatalf("calls = %+v", calls)
	}
}
