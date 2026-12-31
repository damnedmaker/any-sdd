package engine_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func note(text, date string) sdd.SpecPatch {
	return sdd.SpecPatch{Waiting: &text, WaitingDate: &date}
}

func TestAWaitingNoteBlocksNothingAndKeepsTheApproval(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	approved(t, e, "s")
	newTask(t, e, "s", "t", 0)
	must(e.UpdateSpec(ctx, agentWriter("kagent/x"), "s", note("live check", "2027-01-04")))
	later := "soak"
	must(e.UpdateSpec(ctx, writer, "s", sdd.SpecPatch{Waiting: &later}))
	for name, s := range map[string]sdd.Spec{
		"list": must(e.ListSpecs(ctx, writer, sdd.SpecFilter{}))[0],
		"get":  must(e.GetSpec(ctx, writer, "s")).Spec,
	} {
		if s.Waiting != "soak" || s.WaitingDate != "2027-01-04" || s.Status != sdd.SpecApproved || s.Blocked {
			t.Errorf("%s = %+v", name, s)
		}
	}
	if held(t, e, 0) {
		t.Error("start held by a waiting note")
	}
	none := ""
	got := must(e.UpdateSpec(ctx, writer, "s", sdd.SpecPatch{Waiting: &none}))
	if got.Waiting != "" || got.WaitingDate != "" {
		t.Errorf("cleared = %q %q", got.Waiting, got.WaitingDate)
	}
}

func TestAWaitingNoteIsRefused(t *testing.T) {
	e, _ := newEngine(t)
	must(e.CreateSpec(t.Context(), writer, sdd.SpecInput{Name: "s", Title: "T"}))
	for name, p := range map[string]sdd.SpecPatch{
		"not a date":          note("soak", "monday"),
		"a date without text": note("", "2027-01-04"),
		"too long":            note(strings.Repeat("x", 201), ""),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.UpdateSpec(t.Context(), writer, "s", p)
			wantErr(t, err, sdd.ErrInvalid)
		})
	}
}

// due counts the ready events a waiting date recorded on spec s.
func due(t *testing.T, e *engine.Engine) (n int) {
	t.Helper()
	for _, ev := range must(e.History(t.Context(), writer, sdd.HistoryFilter{Spec: "s", Limit: 1000})) {
		if ev.IsReady() && ev.Detail[sdd.DetailWaitingDate] != "" {
			n++
		}
	}
	return n
}

// recordDue runs the pass of several workers at once on the day.
func recordDue(t *testing.T, e *engine.Engine, day int) {
	t.Helper()
	engine.SetNow(e, func() time.Time { return time.Date(2027, 1, day, 0, 0, 0, 0, time.UTC) })
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := e.RecordDueWaits(t.Context(), writer.TenantID); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestAWaitingDateIsReadyOnceUntilANewDate(t *testing.T) {
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		approved(t, e, "s")
		must(e.UpdateSpec(ctx, writer, "s", note("live check", "2027-01-04")))
		for _, step := range []struct {
			day   int
			patch sdd.SpecPatch
			want  int
		}{
			{day: 3, want: 0},
			{day: 4, want: 1},
			{day: 5, want: 1},
			{day: 5, patch: note("still checking", "2027-01-04"), want: 1},
			{day: 5, patch: note("again", "2027-01-05"), want: 2},
		} {
			must(e.UpdateSpec(ctx, writer, "s", step.patch))
			recordDue(t, e, step.day)
			if n := due(t, e); n != step.want {
				t.Fatalf("day %d %+v: ready events = %d, want %d", step.day, step.patch, n, step.want)
			}
		}
	})
}

func TestAWaitingDateWaitsForTheApproval(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	must(e.UpdateSpec(ctx, writer, "s", note("live check", "2027-01-04")))
	recordDue(t, e, 4)
	if n := due(t, e); n != 0 {
		t.Fatalf("in review: ready events = %d", n)
	}
	must(e.Approve(ctx, approver, "s", sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
	recordDue(t, e, 5)
	if n := due(t, e); n != 1 {
		t.Fatalf("approved: ready events = %d", n)
	}
}
