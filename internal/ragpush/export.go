package ragpush

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/damnedmaker/any-sdd/internal/sdd"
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
	if in.Decisions, err = svc.ListDecisions(ctx, p, sdd.DecisionFilter{Spec: name}); err != nil {
		return in, err
	}
	in.Todos, err = svc.ListTodos(ctx, p, sdd.TodoFilter{Spec: name})
	return in, err
}

// maxExportName is the longest file name of a kind an export writes, in bytes:
// file systems stop at 255, and the suffixes need room.
const maxExportName = 200

// Export is Render for files on disk. index.md also holds every decision and
// approval. A kind with a card tree has its latest published body in
// <name>.published.md, as <name>.md and the cards are the working copy. File
// names are short enough for a file system and differ from each other.
func Export(in Input, approvals []sdd.Approval) []File {
	in.Names = exportNames(in)
	files := Render(in)
	files[0].Body += exportRecord(in.Decisions, approvals) + linkList(in.Attached) // files[0] is index.md
	byID := sdd.DecisionsByID(in.Decisions)
	for _, d := range in.Docs {
		k := sdd.CardKey{Kind: d.Kind, Topic: d.Topic}
		if len(in.Trees[k]) == 0 {
			continue // <name>.md is the published body
		}
		// No kind or topic name has a dot, so this collides with nothing.
		files = append(files, File{Path: "specs/" + in.View.Spec.Name + "/" + in.Names[k] + ".published.md",
			Body: renderDoc(in, d, byID)})
	}
	return files
}

// exportNames is the file name of every kind of in: that of the push, cut and
// given a hash of the kind and topic where it is too long or shared (topics
// that differ only in punctuation or case).
func exportNames(in Input) map[sdd.CardKey]string {
	keys := map[sdd.CardKey]bool{}
	for _, d := range in.Docs {
		keys[sdd.CardKey{Kind: d.Kind, Topic: d.Topic}] = true
	}
	for _, k := range in.View.Trees {
		keys[k] = true
	}
	uses := map[string]int{}
	for k := range keys {
		uses[kindFile(k)]++
	}
	names := map[sdd.CardKey]string{}
	for k := range keys {
		name := kindFile(k)
		if len(name) > maxExportName || uses[name] > 1 {
			sum := sha256.Sum256([]byte(string(k.Kind) + "\x00" + k.Topic))
			hash := "-" + hex.EncodeToString(sum[:4])
			if n := maxExportName - len(hash); len(name) > n {
				name = strings.ToValidUTF8(name[:n], "") // drops a rune cut in half
			}
			name += hash
		}
		names[k] = name
	}
	return names
}

// exportRecord is what an export adds to index.md and the push leaves out:
// every decision of the spec and its tasks with all its options and answer, and
// every approval and rejection, oldest first (approvals come newest first).
func exportRecord(decisions []sdd.Decision, approvals []sdd.Approval) string {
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

// linkList is the ## Links section of an export's index.md.
func linkList(ls []sdd.Link) string {
	if len(ls) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## Links\n\n")
	for _, l := range ls {
		on := "the spec"
		if l.Task != nil {
			on = l.Task.String()
		}
		fmt.Fprintf(&b, "- %s on %s, claimed by %s: %s\n", l.Kind, on, l.CreatedBy, l.URL)
	}
	return b.String()
}
