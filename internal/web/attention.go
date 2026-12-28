package web

import (
	"strconv"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// mark is the red "!" of a spec that waits for a person.
type mark struct{ Href, Count, Label string }

// attention is the mark of a spec that is not finished and has an open question
// or an open blocker, nil otherwise. It leads to the oldest open question, else
// to the oldest open blocker.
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
	case len(s.OpenBlockers) > 0:
		n, what = len(s.OpenBlockers), "open blocker"
		m.Href = taskURL(s.OpenBlockers[0])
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

// waitURL is the page of the first thing a "blocked" badge waits for: the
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
