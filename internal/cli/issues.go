package cli

import (
	"log/slog"
	"slices"
	"time"

	"github.com/szymonrychu/any-sdd/internal/config"
	"github.com/szymonrychu/any-sdd/internal/issues"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// issueUpdater builds the label writer and, out of the tenants all returns,
// those it passes over and those that have it on. It passes over none while a
// configured tenant is absent, as with a projects feed stale or not read yet:
// the absent one may want any label kept.
func issueUpdater(c config.Issues, store issues.Store, all func() []sdd.TenantID, log *slog.Logger) (u *issues.Updater, pass, on func() []sdd.TenantID) {
	var sites []issues.Site
	if c.GitHub.TokenFile != "" {
		sites = append(sites, &issues.GitHub{API: issues.GitHubAPI, TokenFile: c.GitHub.TokenFile})
	}
	if c.GitLab.TokenFile != "" {
		sites = append(sites, &issues.GitLab{URL: c.GitLab.URL, TokenFile: c.GitLab.TokenFile})
	}
	on = func() []sdd.TenantID {
		return slices.DeleteFunc(slices.Clone(all()), func(t sdd.TenantID) bool { return !slices.Contains(c.Tenants, string(t)) })
	}
	pass = func() []sdd.TenantID {
		present := on()
		for _, t := range c.Tenants {
			if !slices.Contains(present, sdd.TenantID(t)) {
				log.Warn("issue updates skipped: tenant not in the tenant list", "tenant", t)
				return nil
			}
		}
		return present
	}
	return &issues.Updater{Store: store, Sites: sites, Repositories: c.Repositories, Log: log, Pause: time.Second}, pass, on
}
