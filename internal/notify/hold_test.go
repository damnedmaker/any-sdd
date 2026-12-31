package notify

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// heldRig is an approved spec alpha with one open task, a task "dep" of spec
// else, and a subscription of starter made before anything happened.
type heldRig struct {
	*rig
	task, dep sdd.Task
	sub       sdd.Subscription
}

func newHeldRig(t *testing.T, session string, block func(h *heldRig), labels ...string) *heldRig {
	h := &heldRig{rig: startRig(t)}
	ctx := t.Context()
	must(h.e.CreateSpec(ctx, owner, sdd.SpecInput{Name: "alpha", Title: "T", Labels: labels}))
	h.spec("else")
	h.dep = must(h.e.CreateTask(ctx, owner, sdd.TaskInput{Spec: "else", Title: "dep"}))
	h.task = must(h.e.CreateTask(ctx, owner, sdd.TaskInput{Spec: "alpha", Title: "work"}))
	who := owner
	if session != "" {
		who = agent(starter, session)
	}
	h.sub = must(h.e.Subscribe(ctx, who, sdd.SubscribeInput{Spec: "alpha", Agent: starter}))
	h.answer("alpha", "ok", owner)
	h.toReview("alpha")
	must(h.e.Approve(ctx, owner, "alpha", sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
	block(h)
	must(h.e.AddComment(ctx, owner, "alpha", "a note"))
	return h
}

func (h *heldRig) dependsOn(from, to sdd.Ref) sdd.Edge {
	return must(h.e.AddEdge(h.t.Context(), owner, sdd.Edge{From: from, Relation: sdd.RelDependsOn, To: to}))
}

func waitsForTask(h *heldRig) { h.dependsOn(h.task.Ref(), h.dep.Ref()) }

// backToReview adds a second blocked task, which sends the approved spec back to review.
func (h *heldRig) backToReview() {
	more := must(h.e.CreateTask(h.t.Context(), owner, sdd.TaskInput{Spec: "alpha", Title: "more"}))
	h.dependsOn(more.Ref(), h.dep.Ref())
}

func (h *heldRig) drop(id sdd.TaskID) {
	dropped := sdd.TaskDropped
	must(h.e.UpdateTask(h.t.Context(), owner, id, sdd.TaskPatch{Status: &dropped}))
}

func (h *heldRig) specRef(name string) sdd.Ref {
	return must(h.e.GetSpec(h.t.Context(), owner, name)).Spec.Ref()
}

// startsOnce passes twice and wants one start holding every event since the subscribe.
func (h *heldRig) startsOnce(paths string) {
	h.t.Helper()
	h.agents.next(reply(http.StatusAccepted, `{"session":"s2"}`))
	h.pass()
	h.pass()
	calls := h.agents.got()
	if h.paths() != paths {
		h.t.Fatalf("paths = %s, want %s", h.paths(), paths)
	}
	key := fmt.Sprintf("sdd:acme:%d:%d-%d", h.sub.ID, h.sub.Cursor+1, lastSeq(h.rig, "alpha"))
	if got := calls[len(calls)-1].IdempotencyKey; got != key {
		h.t.Fatalf("batch = %s, want %s", got, key)
	}
	if got := h.current(); got.Session != "s2" || got.PendingFrom != 0 {
		h.t.Fatalf("subscription = %+v", got)
	}
}

func (h *heldRig) current() sdd.Subscription { return h.rig.sub(h.sub.ID) }

func (h *heldRig) waits(paths string) {
	h.t.Helper()
	h.pass()
	h.pass()
	if got := h.current(); h.paths() != paths || got.Cursor != h.sub.Cursor || got.PendingFrom != 0 || got.Session != "" || got.State != sdd.SubActive {
		h.t.Fatalf("paths = %s, subscription = %+v", h.paths(), got)
	}
}

func TestABlockedSpecStartsOneSessionWhenItsWorkIsFree(t *testing.T) {
	var (
		edge     sdd.Edge
		decision sdd.Decision
	)
	for _, tc := range []struct {
		name        string
		block, free func(h *heldRig)
	}{
		{"task waits for a task", waitsForTask, func(h *heldRig) { h.drop(h.dep.ID) }},
		{"spec waits for a spec",
			func(h *heldRig) { h.dependsOn(h.specRef("alpha"), h.specRef("else")) },
			func(h *heldRig) { h.setStatus("else", sdd.SpecArchived) }},
		{"dependency removed",
			func(h *heldRig) { edge = h.dependsOn(h.task.Ref(), h.dep.Ref()) },
			func(h *heldRig) {
				if err := h.e.RemoveEdge(h.t.Context(), owner, edge); err != nil {
					h.t.Fatal(err)
				}
			}},
		{"task waits for an answer",
			func(h *heldRig) {
				decision = must(h.e.AddDecision(h.t.Context(), owner, h.task.Ref().String(), sdd.DecisionInput{Question: "q?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1}))
			},
			func(h *heldRig) { must(h.e.Decide(h.t.Context(), owner, decision.ID, sdd.DecideInput{Answer: "a"})) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHeldRig(t, "", tc.block)
			h.waits("")
			tc.free(h)
			h.startsOnce("/start-x")
		})
	}
}

func TestAStartThatIsNotHeld(t *testing.T) {
	for _, tc := range []struct {
		name   string
		block  func(h *heldRig)
		labels []string
	}{
		{name: "one free task", block: func(h *heldRig) {
			waitsForTask(h)
			must(h.e.CreateTask(h.t.Context(), owner, sdd.TaskInput{Spec: "alpha", Title: "free"}))
		}},
		{name: "a free blocker task", block: func(h *heldRig) {
			waitsForTask(h)
			must(h.e.CreateTask(h.t.Context(), owner, sdd.TaskInput{Spec: "alpha", Title: "b", Kind: sdd.KindBlocker}))
		}},
		{name: "no open task", block: func(h *heldRig) {
			h.drop(h.task.ID)
			h.dependsOn(h.specRef("alpha"), h.specRef("else"))
		}},
		{name: "a question from a person", block: func(h *heldRig) {
			waitsForTask(h)
			d := must(h.e.AddDecision(h.t.Context(), owner, "alpha", sdd.DecisionInput{Question: "q?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1}))
			must(h.e.Decide(h.t.Context(), owner, d.ID, sdd.DecideInput{Ask: "why?"}))
		}},
		{name: "a rejected plan", block: func(h *heldRig) {
			waitsForTask(h)
			h.backToReview()
			must(h.e.Approve(h.t.Context(), owner, "alpha", sdd.ApprovalInput{Verdict: sdd.VerdictReject, Note: "redo"}))
		}},
		{name: "wake none", block: waitsForTask, labels: []string{"wake:none"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHeldRig(t, "", tc.block, tc.labels...)
			if tc.labels != nil {
				// the approval batch of a wake:none spec is dropped
				h.pass()
				h.sub = h.current()
				must(h.e.AddComment(t.Context(), owner, "alpha", "later"))
			}
			h.startsOnce("/start-x")
		})
	}
}

func TestAGoneSessionOfABlockedSpecStartsOneWhenItsWorkIsFree(t *testing.T) {
	h := newHeldRig(t, "s1", waitsForTask)
	h.agents.next(reply(http.StatusGone, "gone"))
	h.pass()
	must(h.e.AddComment(t.Context(), owner, "alpha", "another"))
	h.waits("/wake")
	h.drop(h.dep.ID)
	h.startsOnce("/wake /start-x")
}

func TestAHeldSpecKeepsItsChangesThroughAReview(t *testing.T) {
	h := newHeldRig(t, "", func(h *heldRig) {
		waitsForTask(h)
		// a fresh subscription, so no owner input waits and the batch does not wake in review
		must(h.e.EndSubscription(h.t.Context(), owner, h.sub.ID))
		h.sub = must(h.e.Subscribe(h.t.Context(), owner, sdd.SubscribeInput{Spec: "alpha", Agent: starter}))
	})
	h.backToReview()
	h.waits("")
	must(h.e.Approve(t.Context(), owner, "alpha", sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
	h.drop(h.dep.ID)
	h.startsOnce("/start-x")
}

func TestArchivingAHeldSpecEndsTheSubscription(t *testing.T) {
	h := newHeldRig(t, "", waitsForTask)
	// more than one batch, so the archive is not among the first events read
	for range batchLimit {
		must(h.e.AddComment(t.Context(), owner, "alpha", "more"))
	}
	h.setStatus("alpha", sdd.SpecArchived)
	h.pass()
	h.pass()
	if got := h.current(); h.paths() != "" || got.State != sdd.SubEnded {
		t.Fatalf("paths = %s, subscription = %+v", h.paths(), got)
	}
}

func TestChangesFreedBeforeApprovalGoInTheApprovalStart(t *testing.T) {
	h := newHeldRig(t, "", func(h *heldRig) {
		waitsForTask(h)
		// a fresh subscription, so no owner input waits and the batch does not wake in review
		must(h.e.EndSubscription(h.t.Context(), owner, h.sub.ID))
		h.sub = must(h.e.Subscribe(h.t.Context(), owner, sdd.SubscribeInput{Spec: "alpha", Agent: starter}))
	})
	h.backToReview()
	h.drop(h.dep.ID)
	h.waits("")
	must(h.e.Approve(t.Context(), owner, "alpha", sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
	h.startsOnce("/start-x")
}

func TestARejectedReviewSubscriptionKeepsItsChangesUntilApproval(t *testing.T) {
	h := &heldRig{rig: startRig(t)}
	ctx := t.Context()
	h.spec("alpha")
	h.toReview("alpha")
	h.sub = must(h.e.ListSubscriptions(ctx, owner, "alpha"))[0]
	must(h.e.AddComment(ctx, owner, "alpha", "a note"))
	must(h.e.Approve(ctx, owner, "alpha", sdd.ApprovalInput{Verdict: sdd.VerdictReject, Note: "redo"}))
	h.waits("")
	h.setStatus("alpha", sdd.SpecReview)
	must(h.e.Approve(ctx, owner, "alpha", sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
	h.startsOnce("/start-x")
}

func TestAnApprovalBehindAFullBatchStillStarts(t *testing.T) {
	r := startRig(t)
	r.spec("alpha")
	r.subscribe("alpha", starter, sdd.LevelWork)
	for range batchLimit {
		must(r.e.AddComment(t.Context(), owner, "alpha", "more"))
	}
	r.toReview("alpha")
	must(r.e.Approve(t.Context(), owner, "alpha", sdd.ApprovalInput{Verdict: sdd.VerdictApprove}))
	r.pass()
	r.pass()
	if r.paths() != "/start-x" {
		t.Fatalf("paths = %s", r.paths())
	}
}

func TestAnApprovalOutdatesAnEarlierRejectOrQuestion(t *testing.T) {
	approve := sdd.ApprovalInput{Verdict: sdd.VerdictApprove}
	for name, before := range map[string]func(h *heldRig){
		"reject": func(h *heldRig) {
			must(h.e.Approve(h.t.Context(), owner, "alpha", sdd.ApprovalInput{Verdict: sdd.VerdictReject, Note: "redo"}))
			h.setStatus("alpha", sdd.SpecReview)
		},
		"question": func(h *heldRig) {
			d := must(h.e.AddDecision(h.t.Context(), owner, "alpha", sdd.DecisionInput{Question: "q?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1}))
			must(h.e.Decide(h.t.Context(), owner, d.ID, sdd.DecideInput{Ask: "why?"}))
			must(h.e.Decide(h.t.Context(), owner, d.ID, sdd.DecideInput{Answer: "a"}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHeldRig(t, "", func(h *heldRig) {
				waitsForTask(h)
				h.backToReview()
				before(h)
				must(h.e.Approve(h.t.Context(), owner, "alpha", approve))
			})
			h.waits("")
		})
	}
}

func TestACommentAloneOnABlockedSpecStartsNobody(t *testing.T) {
	for name, tc := range map[string]struct{ block, free func(h *heldRig) }{
		"by a task":            {waitsForTask, func(h *heldRig) { h.drop(h.dep.ID) }},
		"by a spec dependency": {waitsForSpec, func(h *heldRig) { h.setStatus("else", sdd.SpecArchived) }},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHeldRig(t, "", func(h *heldRig) {
				tc.block(h)
				// subscribed after the approval, so the comment's batch holds none
				must(h.e.EndSubscription(h.t.Context(), owner, h.sub.ID))
				h.sub = must(h.e.Subscribe(h.t.Context(), owner, sdd.SubscribeInput{Spec: "alpha", Agent: starter}))
			})
			h.waits("")
			tc.free(h)
			h.startsOnce("/start-x")
			if text := h.lastText(); !strings.Contains(text, `kind="comment_added"`) {
				t.Fatalf("text = %s", text)
			}
		})
	}
}
