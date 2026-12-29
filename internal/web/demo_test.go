package web_test

import (
	"bytes"
	"flag"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/api"
	"github.com/szymonrychu/any-sdd/internal/config"
	"github.com/szymonrychu/any-sdd/internal/engine"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

var updateDemo = flag.Bool("update-demo", false, "rewrite docs/demo")

var (
	// What needs a server: hidden form fields, htmx and the mermaid loader.
	demoServer = regexp.MustCompile(`<input type="hidden"[^>]*>\n?|<script [^>]*(htmx|mermaid)[^>]*></script>\n?| hx-[a-z-]+="[^"]*"`)
	demoLink   = regexp.MustCompile(` (href|src|action)="([^"]*)"`)
	demoDate   = regexp.MustCompile(`\d{4}-\d{2}-\d{2}( \d{2}:\d{2})?`)
)

// docs/demo is a read-only copy of the review page that opens from disk, made
// from invented data. This fails when the pages or their look change;
// `mise run docs:demo` writes it again.
func TestStaticDemoIsCurrent(t *testing.T) {
	got := renderDemo(t)
	dir := filepath.Join("..", "..", "docs", "demo")
	if *updateDemo {
		check(t, os.RemoveAll(dir))
		for name, b := range got {
			p := filepath.Join(dir, filepath.FromSlash(name))
			check(t, os.MkdirAll(filepath.Dir(p), 0o755))
			check(t, os.WriteFile(p, b, 0o644))
		}
		return
	}
	have := map[string][]byte{}
	disk := os.DirFS(dir)
	check(t, fs.WalkDir(disk, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return err
		}
		have[p], err = fs.ReadFile(disk, p)
		return err
	}))
	if !maps.EqualFunc(got, have, bytes.Equal) {
		for _, name := range slices.Sorted(maps.Keys(got)) {
			if !bytes.Equal(got[name], have[name]) {
				t.Log("differs:", name)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(have)) {
			if _, ok := got[name]; !ok {
				t.Log("only in docs/demo:", name)
			}
		}
		t.Fatal("docs/demo is out of date: run `mise run docs:demo`")
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// renderDemo seeds a throwaway database and returns the files of the copy.
func renderDemo(t *testing.T) map[string][]byte {
	ctx := t.Context()
	cfg := config.Default()
	cfg.Database = config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "demo.db")}
	e, err := engine.New(ctx, &cfg, "")
	check(t, err)
	t.Cleanup(func() { _ = e.Close() })
	p := sdd.Principal{Subject: "demo", TenantID: "demo", AllGroups: true}

	const spec = "order-emails"
	_, err = e.CreateSpec(ctx, p, sdd.SpecInput{Name: spec, Title: "Order emails"})
	check(t, err)
	plan := sdd.CardKey{Kind: sdd.DocPlan}
	_, err = e.ImportOutline(ctx, p, spec, sdd.OutlineImport{CardKey: plan, Markdown: "# Order emails\n\nA shopper learns by email what happens to an order.\n\n## Confirmation\n\nOne email with the order number, sent when the order is placed.\n"})
	check(t, err)
	_, err = e.PublishOutline(ctx, p, spec, plan, nil, "")
	check(t, err)
	ask := func(in sdd.DecisionInput) sdd.Decision {
		in.Chosen = -1 // open
		d, err := e.AddDecision(ctx, p, spec, in)
		check(t, err)
		return d
	}
	first := ask(sdd.DecisionInput{Question: "Which emails does a shopper get?", Options: []string{"Order confirmation only", "Confirmation and shipping notice"}, Recommended: 1})
	when := ask(sdd.DecisionInput{Question: "When is the shipping notice sent?", Options: []string{"When the label is printed", "When the carrier picks up"}, Recommended: 1, Parent: first.ID, ParentOption: first.OptionIDs[1]})
	ask(sdd.DecisionInput{Question: "Does the notice carry a tracking link?", Options: []string{"Yes", "No"}, Parent: when.ID, ParentOption: when.OptionIDs[0]})
	ask(sdd.DecisionInput{Question: "Which sender address is used?", Options: []string{"orders@example.com", "hello@example.com"}})
	chosen := 1
	_, err = e.Decide(ctx, p, first.ID, sdd.DecideInput{Chosen: &chosen})
	check(t, err)
	review := sdd.SpecReview
	_, err = e.UpdateSpec(ctx, p, spec, sdd.SpecPatch{Status: &review})
	check(t, err)

	base := start(t, e, api.Local(p))
	review1 := "/specs/" + spec + "/approvals"
	step := "/specs/" + spec + "/decisions/step"
	doc := "/specs/" + spec + "/outline/plan/doc?version=1"
	pages := map[string]string{review1: "index.html", step: "step.html", doc: "plan.html"}
	decisions, err := e.ListDecisions(ctx, p, sdd.DecisionFilter{Spec: spec})
	check(t, err)
	for _, d := range decisions {
		if !d.Locked { // a locked question has no step page
			n := strconv.FormatInt(d.ID, 10)
			pages[step+"?d="+n] = "step-" + n + ".html"
		}
	}
	files := map[string][]byte{}
	for route, name := range pages {
		resp, body := get(t, base+route)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: status %d", route, resp.StatusCode)
		}
		body = demoServer.ReplaceAllString(body, "")
		// Links into the copy turn relative, assets too; all others and the
		// form targets go away, and nothing can be submitted.
		body = demoLink.ReplaceAllStringFunc(body, func(m string) string {
			g := demoLink.FindStringSubmatch(m)
			attr, to := g[1], g[2]
			path, anchor, hasAnchor := strings.Cut(to, "#")
			if hasAnchor {
				anchor = "#" + anchor
			}
			if file, ok := pages[path]; ok && attr == "href" {
				return ` href="` + file + anchor + `"`
			}
			if asset, ok := strings.CutPrefix(path, "/static/"); ok {
				asset, _, _ = strings.Cut(asset, "?")
				b, err := os.ReadFile(filepath.Join("static", asset))
				check(t, err)
				files["static/"+asset] = bytes.ReplaceAll(b, []byte(`url("/static/`), []byte(`url("`))
				return " " + attr + `="static/` + asset + `"`
			}
			if attr == "href" && to == anchor {
				return m
			}
			return ""
		})
		body = strings.ReplaceAll(body, `<button type="submit"`, `<button type="submit" disabled`)
		body = strings.ReplaceAll(body, "<main>\n", "<main>\n<p class=\"muted\">Read-only copy with invented data. Nothing you click is saved.</p>\n")
		// Read-only: nothing to submit to, and nothing that asks a server.
		if strings.Count(body, `<button type="submit"`) != strings.Count(body, `<button type="submit" disabled`) ||
			strings.Contains(body, " action=") || strings.Contains(body, " hx-") {
			t.Errorf("%s can still send something", name)
		}
		files[name] = []byte(demoDate.ReplaceAllString(body, "2030-01-15"))
	}
	fonts, err := filepath.Glob(filepath.Join("static", "fonts", "*"))
	check(t, err)
	for _, f := range fonts {
		if strings.HasPrefix(filepath.Base(f), ".") {
			continue
		}
		files["static/fonts/"+filepath.Base(f)], err = os.ReadFile(f)
		check(t, err)
	}
	return files
}
