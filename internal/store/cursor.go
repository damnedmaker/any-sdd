package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// RAGCursor returns the last event seq pushed to any-rag, 0 when unset.
func (tx *Tx) RAGCursor(ctx context.Context, t sdd.TenantID) (int64, error) {
	var seq int64
	err := tx.row(ctx, `SELECT seq FROM rag_cursor WHERE tenant_id = ?`, t).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

// SetRAGCursor stores seq as the tenant's RAG cursor.
func (tx *Tx) SetRAGCursor(ctx context.Context, t sdd.TenantID, seq int64) error {
	_, err := tx.exec(ctx, `INSERT INTO rag_cursor (tenant_id, seq) VALUES (?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET seq = excluded.seq, updated_at = {now}`, t, seq)
	return err
}

// RAGBacklog returns when the tenant's RAG cursor was last stored (zero when
// never) and how many events come after it.
func (tx *Tx) RAGBacklog(ctx context.Context, t sdd.TenantID) (pushed time.Time, events int64, err error) {
	err = tx.row(ctx, `SELECT updated_at FROM rag_cursor WHERE tenant_id = ?`, t).Scan(ts{&pushed})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return pushed, 0, err
	}
	err = tx.row(ctx, `SELECT COUNT(*) FROM events WHERE tenant_id = ?
		AND seq > COALESCE((SELECT seq FROM rag_cursor WHERE tenant_id = ?), 0)`, t, t).Scan(&events)
	return pushed, events, err
}
