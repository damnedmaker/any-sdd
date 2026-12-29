package cli

import (
	"log/slog"
	"slices"
	"time"

	"github.com/szymonrychu/any-sdd/internal/config"
	"github.com/szymonrychu/any-sdd/internal/issues"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// issueUpdater builds the label writer and the tenants that have it on, out of
// those all returns.
func issueUpdater(c config.Issues, store issues.Store, all func() []sdd.TenantID, log *slog.Logger) (*issues.Updater, func() []sdd.TenantID) {
	var sites []issues.Site
	if c.GitHub.TokenFile != "" {
		sites = append(sites, &issues.GitHub{API: issues.GitHubAPI, TokenFile: c.GitHub.TokenFile})
	}
	if c.GitLab.TokenFile != "" {
		sites = append(sites, &issues.GitLab{URL: c.GitLab.URL, TokenFile: c.GitLab.TokenFile})
	}
	tenants := func() []sdd.TenantID {
		return slices.DeleteFunc(slices.Clone(all()), func(t sdd.TenantID) bool { return !slices.Contains(c.Tenants, string(t)) })
	}
	return &issues.Updater{Store: store, Sites: sites, Repositories: c.Repositories, Log: log, Pause: time.Second}, tenants
}
