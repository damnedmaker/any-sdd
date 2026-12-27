package engine_test

import (
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

func TestDocPart(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	must(e.CreateSpec(ctx, writer, sdd.SpecInput{Name: "s", Title: "T"}))
	d := must(e.PutDoc(ctx, writer, "s", sdd.DocInput{Kind: sdd.DocPlan, Body: "# Plan\n\n## Żaba\n\nbody\n\n### Deep\n\n## Other\n"}))
	retro := must(e.PutDoc(ctx, writer, "s", sdd.DocInput{Kind: sdd.DocRetro, Body: "# Retro\n"}))
	_, toc, err := sdd.DocPart(ctx, e, writer, d, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range toc {
		got = append(got, strings.Repeat("#", s.Level)+s.Title)
	}
	if strings.Join(got, " ") != "#Plan ##Żaba ###Deep ##Other" {
		t.Fatalf("contents = %q", got)
	}

	part, _, err := sdd.DocPart(ctx, e, writer, d, false, toc[1].Card)
	if err != nil {
		t.Fatal(err)
	}
	if want := "## Żaba\n\nbody\n\n### Deep\n"; part.Body != want || !strings.Contains(d.Body, want) || toc[1].Size != len([]rune(want)) {
		t.Fatalf("card = %q (size %d), want %q", part.Body, toc[1].Size, want)
	}

	_, other, err := sdd.DocPart(ctx, e, writer, retro, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{9999, other[0].Card} {
		_, _, err = sdd.DocPart(ctx, e, writer, d, false, id)
		wantErr(t, err, sdd.ErrNotFound)
	}
	_, _, err = sdd.DocPart(ctx, e, writer, d, true, toc[1].Card)
	wantErr(t, err, sdd.ErrInvalid)

	secret := "unpublished"
	must(e.UpdateCard(ctx, writer, "s", toc[1].Card, sdd.CardPatch{Body: &secret}))
	for _, c := range []int{0, toc[1].Card} {
		part, sections, err := sdd.DocPart(ctx, e, writer, d, c == 0, c)
		wantErr(t, err, sdd.ErrConflict)
		if part.Body != "" || sections != nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("unpublished text returned: %q %v %v", part.Body, sections, err)
		}
	}
}
