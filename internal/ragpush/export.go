package ragpush

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// Load reads what Render needs of one spec, except the comments and the links.
func Load(ctx context.Context, svc sdd.Service, p sdd.Principal, name string) (Input, error) {
	var in Input
	var err error
	if in.View, err = svc.GetSpec(ctx, p, name); err != nil {
		return in, err
	}
	for _, m := range in.View.Docs {
		d, err := svc.GetDoc(ctx, p, name, m.Kind, m.Version)
		if err != nil {
			return in, err
		}
		in.Docs = append(in.Docs, d)
	}
	in.Trees = map[sdd.CardKey][]sdd.OutlineNode{}
	for _, k := range in.View.Trees {
		if in.Trees[k], err = svc.Outline(ctx, p, name, k); err != nil {
			return in, err
		}
	}
	if in.Tasks, err = svc.ListTasks(ctx, p, sdd.TaskFilter{Spec: name}); err != nil {
		return in, err
	}
	if in.Graph, err = svc.Graph(ctx, p, name); err != nil {
		return in, err
	}
	in.Decisions, err = svc.ListDecisions(ctx, p, sdd.DecisionFilter{Spec: name})
	return in, err
}

// ExportRecord is what an export adds to index.md and the push leaves out:
// every decision of the spec and its tasks with all its options and answer, and
// every approval and rejection, oldest first (approvals come newest first).
func ExportRecord(decisions []sdd.Decision, approvals []sdd.Approval) string {
	var b strings.Builder
	byID := sdd.DecisionsByID(decisions)
	if len(decisions) > 0 {
		b.WriteString("\n## Decisions in full\n")
	}
	for _, d := range decisions {
		b.WriteString("\n" + decisionBlock(d, nil, byID))
		if d.Task != nil {
			fmt.Fprintf(&b, "\nOn task %s.\n", d.Task)
		}
		if d.InfoRequest != "" {
			fmt.Fprintf(&b, "\nMore information asked: %s\n", d.InfoRequest)
		}
	}
	if len(approvals) > 0 {
		b.WriteString("\n## All approvals\n")
	}
	for _, a := range slices.Backward(approvals) {
		fmt.Fprintf(&b, "\n### Approval %d: %s by %s on %s\n", a.ID, a.Verdict, a.ByName, a.At.UTC().Format(time.RFC3339))
		var versions []string
		for _, k := range slices.Sorted(maps.Keys(a.Versions)) {
			versions = append(versions, fmt.Sprintf("%s %d", k, a.Versions[k]))
		}
		if len(versions) > 0 {
			fmt.Fprintf(&b, "\nVersions: %s\n", strings.Join(versions, ", "))
		}
		if a.Note != "" {
			fmt.Fprintf(&b, "\n%s\n", a.Note)
		}
	}
	return b.String()
}
