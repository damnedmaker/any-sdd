package web

import (
	"strconv"
	"strings"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// mark is the sign on a spec that waits: the red "!" when it waits for a
// person, the grey chain when it only waits for another spec.
type mark struct {
	Href, Count, Label string
	Chain              bool
}

// attention is the mark of a spec that is not finished and waits, nil
// otherwise. The "!" leads to the oldest open question, else to the to-dos,
// else to the oldest open blocker.
func attention(s sdd.Spec) *mark {
	if s.Status == sdd.SpecDone || s.Status == sdd.SpecArchived {
		return nil
	}
	var m mark
	var n int
	var what string
	switch {
	case len(s.OpenDecisions) > 0:
		n, what = len(s.OpenDecisions), "open question"
		m.Href = decisionURL(s.Name, s.OpenDecisions[0])
	case len(s.OpenTodos) > 0:
		n, what = len(s.OpenTodos), "open to-do"
		m.Href = todoURL(s.OpenTodos[0].ID)
	case len(s.OpenBlockers) > 0:
		n, what = len(s.OpenBlockers), "open blocker"
		m.Href = taskURL(s.OpenBlockers[0])
	case specBlocked(s) && len(s.BlockedBy) > 0:
		m = mark{Href: refURL(s.BlockedBy[0]), Count: after(s.BlockedBy), Chain: true}
		m.Label = s.Ref().String() + ": " + m.Count
		return &m
	default:
		return nil
	}
	if n > 1 {
		what += "s"
	}
	m.Count = strconv.Itoa(n) + " " + what
	m.Label = s.Ref().String() + ": " + m.Count
	return &m
}

// todoURL is the place of a to-do on the page of the to-dos.
func todoURL(id int64) string { return "/todo#todo-" + strconv.FormatInt(id, 10) }

// after names what something waits for by order alone.
func after(by []sdd.Ref) string {
	refs := make([]string, len(by))
	for i, r := range by {
		refs[i] = r.String()
	}
	return "after " + strings.Join(refs, ", ")
}

// reason is one thing a spec waits for.
type reason struct {
	Text string `json:"text"`
	Href string `json:"href"`
}

// reasons lists what the unfinished spec s waits for: the open questions, the
// open to-dos, the open blockers and then what it depends on.
func reasons(s sdd.Spec, questions []sdd.Decision) []reason {
	if s.Status == sdd.SpecDone || s.Status == sdd.SpecArchived {
		return nil
	}
	var out []reason
	for _, d := range questions {
		out = append(out, reason{"Question: " + d.Question, decisionURL(s.Name, d.ID)})
	}
	for _, d := range s.OpenTodos {
		out = append(out, reason{"To do: " + d.Title, todoURL(d.ID)})
	}
	for _, id := range s.OpenBlockers {
		out = append(out, reason{"Open blocker " + sdd.Ref{Type: sdd.NodeTask, ID: int64(id)}.String(), taskURL(id)})
	}
	for _, r := range s.BlockedBy {
		out = append(out, reason{"After " + r.String(), refURL(r)})
	}
	return out
}

// firstReason is the line of a board card, nil when the spec waits for nothing.
func firstReason(s sdd.Spec) *reason {
	var oldest []sdd.Decision
	if len(s.OpenDecisions) > 0 {
		oldest = []sdd.Decision{{ID: s.OpenDecisions[0], Question: s.OpenQuestion}}
	}
	if rs := reasons(s, oldest); len(rs) > 0 {
		return &rs[0]
	}
	return nil
}

// badge is the sign on a task or graph node that waits.
type badge struct{ Class, Text, Href string }

// taskBadge says "after" for a task only task order holds, else "blocked".
func taskBadge(t sdd.Task) badge {
	if by := t.After(); len(by) > 0 {
		return badge{"after", after(by), refURL(by[0])}
	}
	if len(t.BlockedByDecisions) == 0 && len(t.BlockedByTodos) > 0 {
		return badge{"blocked", "blocked", todoURL(t.BlockedByTodos[0])}
	}
	return badge{"blocked", "blocked", waitURL(t.Spec, nil, t.BlockedByDecisions)}
}

func decisionURL(spec string, id int64) string {
	return specURL(spec) + "/approvals#decision-" + strconv.FormatInt(id, 10)
}

// refURL is the page of a task or, by S-<id>, of a spec.
func refURL(r sdd.Ref) string {
	if r.Type == sdd.NodeTask {
		return taskURL(sdd.TaskID(r.ID))
	}
	return specURL(r.String())
}

// waitURL is the page of the first thing a badge or mark waits for: the
// target of a dependency, else a decision of the spec; empty when neither.
func waitURL(spec string, by []sdd.Ref, decisions []int64) string {
	switch {
	case len(by) > 0:
		return refURL(by[0])
	case len(decisions) > 0:
		return decisionURL(spec, decisions[0])
	}
	return ""
}
