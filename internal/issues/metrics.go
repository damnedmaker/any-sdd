package issues

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// Metrics serves the state of the issue updates in the Prometheus text format,
// read from the database on every scrape like the rag push metrics.
func Metrics(src Store, tenants func() []sdd.TenantID, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var failing, last strings.Builder
		for _, t := range tenants() {
			rows, err := src.IssueUpdates(r.Context(), t)
			if err != nil {
				log.Warn("issue metrics", "tenant", t, "err", err)
				continue
			}
			n, written := 0, time.Time{}
			for _, row := range rows {
				if row.Attempts > 0 {
					n++
				} else if row.UpdatedAt.After(written) {
					written = row.UpdatedAt
				}
			}
			_, _ = fmt.Fprintf(&failing, "any_sdd_issue_updates_failing{tenant=%q} %d\n", t, n)
			if !written.IsZero() {
				_, _ = fmt.Fprintf(&last, "any_sdd_issue_last_update_timestamp_seconds{tenant=%q} %d\n", t, written.Unix())
			}
		}
		_, _ = fmt.Fprintf(w, "# HELP any_sdd_issue_updates_failing Issues whose label could not be written yet.\n# TYPE any_sdd_issue_updates_failing gauge\n%s"+
			"# HELP any_sdd_issue_last_update_timestamp_seconds Time of the newest label still on an issue.\n# TYPE any_sdd_issue_last_update_timestamp_seconds gauge\n%s", failing.String(), last.String())
	}
}
