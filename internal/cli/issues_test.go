package cli

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/config"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// An absent tenant is not one without links: its labels must not be removed.
func TestIssuePassWaitsForEveryConfiguredTenant(t *testing.T) {
	var all []sdd.TenantID
	_, pass, _ := issueUpdater(config.Issues{Tenants: []string{"a", "b"}}, nil, func() []sdd.TenantID { return all }, slog.New(slog.DiscardHandler))
	for _, tc := range []struct{ all, want []sdd.TenantID }{
		{[]sdd.TenantID{"a", "other"}, nil},
		{[]sdd.TenantID{"a", "other", "b"}, []sdd.TenantID{"a", "b"}},
		{nil, nil},
	} {
		all = tc.all
		if got := pass(); !slices.Equal(got, tc.want) {
			t.Errorf("tenants %v: passes over %v, want %v", tc.all, got, tc.want)
		}
	}
}
