package engine

import (
	"context"
	"strings"
	"time"

	"github.com/damnedmaker/any-sdd/internal/sdd"
	"github.com/damnedmaker/any-sdd/internal/store"
)

// setWaiting applies the waiting note fields of patch to s.
func setWaiting(ctx context.Context, tx *store.Tx, t sdd.TenantID, s sdd.Spec, patch sdd.SpecPatch) error {
	note, date := s.Waiting, s.WaitingDate
	if patch.Waiting != nil {
		if note = strings.TrimSpace(*patch.Waiting); note == "" {
			date = ""
		}
	}
	if patch.WaitingDate != nil {
		date = *patch.WaitingDate
	}
	if err := sdd.ValidWaiting(note, date); err != nil {
		return err
	}
	return tx.SetSpecWaiting(ctx, t, s.ID, note, date)
}

// RecordDueWaits records a ready event, once per date, on each approved or
// in_progress spec of t whose waiting date has come (UTC). A trusted worker
// API like the subscription methods.
func (e *Engine) RecordDueWaits(ctx context.Context, t sdd.TenantID) error {
	p := sdd.Principal{Subject: "any-sdd-worker", TenantID: t}
	return e.st.Tx(ctx, func(tx *store.Tx) error {
		specs, err := tx.ClaimDueWaits(ctx, t, e.now().UTC().Format(time.DateOnly))
		if err != nil {
			return err
		}
		for _, s := range specs {
			if err := event(ctx, tx, p, s, sdd.EvDecision, map[string]string{"op": sdd.OpReady, sdd.DetailWaitingDate: s.WaitingDate, "waiting": s.Waiting}); err != nil {
				return err
			}
		}
		return nil
	})
}
