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

// IssueLink is a link of kind issue with the state of what it hangs on.
type IssueLink struct {
	URL  string
	Spec SpecStatus
	Task TaskStatus // empty for a link on the spec
}

// IssueUpdate is what any-sdd has written, or is writing, on one issue.
type IssueUpdate struct {
	Issue       string   // host/repository#number
	Labels      []string // the labels that may be on the issue
	Attempts    int      // 0 once Labels are confirmed
	NextAttempt time.Time
	LastError   string
	UpdatedAt   time.Time // set by the store
}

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

// A query or fragment parameter carries a credential when its lower-case name is
// one of credentialParams or ends in one of credentialSuffixes.
var (
	credentialParams   = []string{"password", "key", "api_key", "apikey", "sig"}
	credentialSuffixes = []string{"token", "secret", "signature", "credential"}
)

// hasCredential reports whether a query or fragment sets such a parameter. It splits by hand: url.ParseQuery drops pairs with a ';'.
func hasCredential(s string) bool {
	for _, pair := range strings.FieldsFunc(s, func(r rune) bool { return r == '&' || r == ';' || r == '?' }) {
		name, _, ok := strings.Cut(pair, "=")
		if n, err := url.QueryUnescape(name); err == nil {
			name = n
		}
		name = strings.ToLower(name)
		ends := func(suffix string) bool { return strings.HasSuffix(name, suffix) }
		if ok && (slices.Contains(credentialParams, name) || slices.ContainsFunc(credentialSuffixes, ends)) {
			return true
		}
	}
	return false
}

// Validate checks the kind and that URL is an absolute http or https URL
// without a login or a credential parameter, which would be stored, kept in
// history and backups, and shown to every reader.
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
	if hasCredential(u.RawQuery) || hasCredential(u.EscapedFragment()) {
		return fmt.Errorf("%w: a link URL must not carry a token, key, password or signature in its query or fragment", ErrInvalid)
	}
	return nil
}
