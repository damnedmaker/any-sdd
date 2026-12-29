package ragpush

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// Backlog reads the push state from the database; *engine.Engine implements it.
type Backlog interface {
	RAGBacklog(ctx context.Context, t sdd.TenantID) (pushed time.Time, events int64, err error)
}

// Metrics serves the push state of the tenants in the Prometheus text format.
// It reads the database on every scrape, so it holds across restarts and also
// when another process pushes. A tenant that cannot be read is left out; one
// never pushed has no timestamp. The only label is the tenant.
func Metrics(src Backlog, tenants func() []sdd.TenantID, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var last, waiting strings.Builder
		for _, t := range tenants() {
			pushed, events, err := src.RAGBacklog(r.Context(), t)
			if err != nil {
				log.Warn("rag metrics", "tenant", t, "err", err)
				continue
			}
			// tenant is a validated name, so %q needs no other escaping
			if !pushed.IsZero() {
				_, _ = fmt.Fprintf(&last, "any_sdd_rag_last_push_timestamp_seconds{tenant=%q} %d\n", t, pushed.Unix())
			}
			_, _ = fmt.Fprintf(&waiting, "any_sdd_rag_backlog_events{tenant=%q} %d\n", t, events)
		}
		_, _ = fmt.Fprintf(w, "# HELP any_sdd_rag_last_push_timestamp_seconds Time of the last successful push to any-rag.\n# TYPE any_sdd_rag_last_push_timestamp_seconds gauge\n%s"+
			"# HELP any_sdd_rag_backlog_events Events not yet pushed to any-rag.\n# TYPE any_sdd_rag_backlog_events gauge\n%s", last.String(), waiting.String())
	}
}
