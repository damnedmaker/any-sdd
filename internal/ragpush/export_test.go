package ragpush_test

import (
	"path"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/szymonrychu/any-sdd/internal/ragpush"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// Export shortens and disambiguates file names; Render, which the push uses,
// must keep them, as the path is the identity of a pushed document.
func TestExportFileNames(t *testing.T) {
	long := strings.Repeat("ż", 150) // 300 bytes
	topics := []string{long, long + " x", "a b", "A-B!", "plain"}
	in := ragpush.Input{View: sdd.SpecView{Spec: sdd.Spec{ID: 1, Name: "alpha"}}, Trees: map[sdd.CardKey][]sdd.OutlineNode{}}
	for i, topic := range topics {
		k := sdd.CardKey{Kind: sdd.DocResearch, Topic: topic}
		in.Docs = append(in.Docs, sdd.Document{DocMeta: sdd.DocMeta{Spec: "alpha", Kind: k.Kind, Topic: topic, Version: 1}, Body: "published"})
		in.View.Trees = append(in.View.Trees, k)
		in.Trees[k] = []sdd.OutlineNode{{Card: sdd.Card{ID: i + 1, Title: "Root"}}}
	}

	seen := map[string]bool{}
	published := 0
	for _, f := range ragpush.Export(in, nil) {
		if seen[f.Path] {
			t.Errorf("path written twice: %s", f.Path)
		}
		seen[f.Path] = true
		for _, e := range strings.Split(f.Path, "/") {
			if len(e) > 255 || !utf8.ValidString(e) {
				t.Errorf("bad file name, %d bytes: %s", len(e), e)
			}
		}
		if strings.HasSuffix(path.Base(f.Path), ".published.md") {
			published++
		}
	}
	if published != len(topics) || !seen["specs/alpha/research-plain.md"] {
		t.Errorf("published %d, paths %v", published, seen)
	}

	var pushed []string
	for _, f := range ragpush.Render(in) {
		pushed = append(pushed, f.Path)
	}
	all := strings.Join(pushed, " ")
	for _, want := range []string{"specs/alpha/research-" + long + ".md", "specs/alpha/research-" + long + "-x.md", "specs/alpha/research-a-b.md"} {
		if !strings.Contains(all, want) {
			t.Errorf("push path changed, missing %s", want)
		}
	}
	if n := strings.Count(all, "specs/alpha/research-a-b.md"); n != 2 || strings.Contains(all, "published") {
		t.Errorf("push paths changed: %s", all)
	}
}
