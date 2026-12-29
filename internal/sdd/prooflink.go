package sdd

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
)

// LinkKind says what the URL of a Link points at.
type LinkKind string

// Link kinds.
const (
	LinkPullRequest LinkKind = "pull_request"
	LinkCommit      LinkKind = "commit"
	LinkCIRun       LinkKind = "ci_run"
	LinkRelease     LinkKind = "release"
	LinkIssue       LinkKind = "issue"
)

// LinkKinds lists every LinkKind.
var LinkKinds = []LinkKind{LinkPullRequest, LinkCommit, LinkCIRun, LinkRelease, LinkIssue}

// MaxLinkURL is the longest URL of a link, in bytes.
const MaxLinkURL = 2000

// Link is a typed URL on a spec or one of its tasks. It is what the writer
// claims: any-sdd does not open it.
type Link struct {
	ID        int64     `json:"id"`
	Spec      string    `json:"spec"`
	Task      *Ref      `json:"task,omitempty"` // nil for a link on the spec
	Kind      LinkKind  `json:"kind"`
	URL       string    `json:"url"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// LinkInput is the link to add.
type LinkInput struct {
	Kind LinkKind `json:"kind"`
	URL  string   `json:"url"`
}

// Validate checks the kind and that URL is an absolute http or https URL
// without a login, which would be stored and shown to every reader.
func (in LinkInput) Validate() error {
	if !slices.Contains(LinkKinds, in.Kind) {
		return fmt.Errorf("%w: link kind %q, want one of %v", ErrInvalid, in.Kind, LinkKinds)
	}
	// The messages do not repeat the URL: it may carry a password.
	if len(in.URL) > MaxLinkURL || strings.ContainsFunc(in.URL, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }) {
		return fmt.Errorf("%w: a link URL is at most %d bytes without spaces or control characters", ErrInvalid, MaxLinkURL)
	}
	u, err := url.Parse(in.URL)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil {
		return fmt.Errorf("%w: a link needs an http or https URL without a user or password", ErrInvalid)
	}
	return nil
}
