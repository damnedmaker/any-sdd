package sdd

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Compile renders a card tree as markdown, depth first: each title is an ATX
// heading at depth+1 (capped at h6) with the body below it, and one blank
// line separates cards.
func Compile(tree []OutlineNode) string {
	parts, _ := renderCards(tree)
	return joinCards(parts)
}

// Section is one card in the contents of a document.
type Section struct {
	Card  int    `json:"card"`
	Title string `json:"title"`
	Level int    `json:"level"`
	Size  int    `json:"size"` // characters of the card's markdown, nested cards included
}

// DocPart reads a part of a published document: with toc its sections, with a
// card id d with only that card and its nested cards as the body. Versions are
// stored without card ids, so the parts come from the card tree and only when
// it compiles to exactly d.Body (else ErrConflict): unpublished card text is
// never returned.
func DocPart(ctx context.Context, svc Service, p Principal, d Document, toc bool, card int) (Document, []Section, error) {
	if toc && card != 0 {
		return Document{}, nil, fmt.Errorf("%w: give either toc or card, not both", ErrInvalid)
	}
	tree, err := svc.Outline(ctx, p, d.Spec, CardKey{Kind: d.Kind, Topic: d.Topic})
	if err != nil {
		return Document{}, nil, err
	}
	parts, sections := renderCards(tree)
	if joinCards(parts) != d.Body {
		return Document{}, nil, fmt.Errorf("%w: the %s cards differ from version %d; read the whole document, or publish the outline and read the latest version", ErrConflict, d.Kind, d.Version)
	}
	// A card's nested cards follow it directly, all at a greater depth.
	for i, n := range subtreeSizes(tree) {
		md := joinCards(parts[i : i+n])
		sections[i].Size = utf8.RuneCountInString(md)
		if !toc && sections[i].Card == card {
			d.Body, d.ImplPlan = md, nil
			return d, nil, nil
		}
	}
	if !toc {
		return Document{}, nil, NotFound("card %d in the %s document of spec %s", card, d.Kind, d.Spec)
	}
	return Document{}, sections, nil
}

// renderCards returns the markdown and the section (without size) of each
// card, depth first.
func renderCards(tree []OutlineNode) (parts []string, sections []Section) {
	WalkCards(tree, func(level int, n OutlineNode) {
		part := strings.Repeat("#", level) + " " + n.Title
		if body := strings.TrimRight(n.Body, "\n"); body != "" {
			part += "\n\n" + body
		}
		parts = append(parts, part)
		sections = append(sections, Section{Card: n.ID, Title: n.Title, Level: level})
	})
	return parts, sections
}

func joinCards(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n") + "\n"
}

// subtreeSizes returns, depth first, the number of cards in each card's branch.
func subtreeSizes(tree []OutlineNode) (sizes []int) {
	for _, n := range tree {
		below := subtreeSizes(n.Children)
		sizes = append(append(sizes, len(below)+1), below...)
	}
	return sizes
}
