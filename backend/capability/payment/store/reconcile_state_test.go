package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
)

// This file proves the reconciliation claim/lease/finish/fail state machine on
// a real SQLite database: a live lease refuses a concurrent claim, an expired
// lease is taken over with a bumped attempt count, an earlier claim's terminal
// write is fenced, and a failed run reads back with its closed failure code.

// TestSQLite_ClaimRejectsConcurrentLiveRun proves a second claim of the same day
// while the first lease is still live returns the conflict and does not touch
// the in-flight row.
func TestSQLite_ClaimRejectsConcurrentLiveRun(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()

	first, err := s.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-1")
	if err != nil {
		t.Fatalf("claim first: %v", err)
	}
	if _, err := s.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-2"); !errors.Is(err, api.ErrReconciliationRunning) {
		t.Fatalf("second claim err = %v, want ErrReconciliationRunning", err)
	}

	row := runRow(t, db, "2026-12-17")
	if row.ID != first.RunID || row.Status != api.ReconciliationStatusRunning || row.AttemptCount != 1 {
		t.Fatalf("row = %+v, want the first claim running attempt 1", row)
	}
	if !row.LeaseExpiresAt.After(fixedClock) {
		t.Fatalf("lease %v is not after the fixed clock %v", row.LeaseExpiresAt, fixedClock)
	}
}

// TestSQLite_ExpiredLeaseTakeoverFencesOldClaim proves an expired lease lets a
// later claimant take over the same row (attempt count bumped, run id renewed),
// and the earlier claim's finish/fail are fenced instead of overwriting the
// newer attempt.
func TestSQLite_ExpiredLeaseTakeoverFencesOldClaim(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()

	first, err := s.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-1")
	if err != nil {
		t.Fatalf("claim first: %v", err)
	}
	// Lapse the first lease directly: a crashed worker's claim must not keep the
	// day locked forever.
	past := fixedClock.Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx,
		`UPDATE payment_reconciliation_runs SET lease_expires_at = ? WHERE day = ?`, past, "2026-12-17"); err != nil {
		t.Fatalf("lapse lease: %v", err)
	}

	second, err := s.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-2")
	if err != nil {
		t.Fatalf("claim takeover: %v", err)
	}
	row := runRow(t, db, "2026-12-17")
	if row.ID != "run-2" || row.AttemptCount != 2 || row.Status != api.ReconciliationStatusRunning {
		t.Fatalf("takeover row = %+v, want run-2 attempt 2 running", row)
	}

	// The earlier claim lost the lease: its terminal writes must be fenced.
	staleReport := api.ReconcileReport{Day: "2026-12-17", RunID: "run-1", Checked: 1, Mismatched: 0,
		Items: []string{"matched|order-1|100 cents"}}
	if err := s.FinishReconciliation(ctx, first, staleReport, nil); !errors.Is(err, api.ErrReconciliationFenced) {
		t.Fatalf("stale finish err = %v, want ErrReconciliationFenced", err)
	}
	if err := s.FailReconciliation(ctx, first, string(api.ReconciliationFailureInternal), "stale"); !errors.Is(err, api.ErrReconciliationFenced) {
		t.Fatalf("stale fail err = %v, want ErrReconciliationFenced", err)
	}
	row = runRow(t, db, "2026-12-17")
	if row.ID != "run-2" || row.Status != api.ReconciliationStatusRunning {
		t.Fatalf("row after fenced writes = %+v, must still be run-2 running", row)
	}

	// The newer claim finishes cleanly.
	freshReport := api.ReconcileReport{Day: "2026-12-17", RunID: "run-2", Checked: 1, Mismatched: 1,
		Items: []string{"missing_order||prov-x has no local order"}}
	if err := s.FinishReconciliation(ctx, second, freshReport, nil); err != nil {
		t.Fatalf("finish takeover claim: %v", err)
	}
	row = runRow(t, db, "2026-12-17")
	if row.Status != api.ReconciliationStatusDone || row.AttemptCount != 2 || row.Checked != 1 || row.Mismatched != 1 {
		t.Fatalf("finished row = %+v, want done attempt 2", row)
	}
}

// TestSQLite_FailedRunReadsBack proves a failed attempt persists its closed
// failure code, safe summary and retained attempt count, and is readable
// through the run lookup and list filter.
func TestSQLite_FailedRunReadsBack(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()

	claim, err := s.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-1")
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := s.FailReconciliation(ctx, claim,
		string(api.ReconciliationFailureProviderUnavailable), "upstream timed out after 5s"); err != nil {
		t.Fatalf("fail: %v", err)
	}

	run, err := s.FindReconciliationRun(ctx, "run-1")
	if err != nil {
		t.Fatalf("find failed run: %v", err)
	}
	if run.Status != api.ReconciliationStatusFailed {
		t.Fatalf("status = %q, want failed", run.Status)
	}
	if run.FailureCode != string(api.ReconciliationFailureProviderUnavailable) {
		t.Fatalf("failure code = %q, want provider_unavailable", run.FailureCode)
	}
	if run.FailureSummary != "upstream timed out after 5s" {
		t.Fatalf("failure summary = %q", run.FailureSummary)
	}
	if run.AttemptCount != 1 {
		t.Fatalf("attempt count = %d, want 1 (retained)", run.AttemptCount)
	}
	if run.FinishedAt.IsZero() || !run.LeaseExpiresAt.IsZero() {
		t.Fatalf("finished_at=%v lease_expires_at=%v, want finished set and lease cleared", run.FinishedAt, run.LeaseExpiresAt)
	}

	page, err := s.ListReconciliations(ctx, api.ReconciliationQuery{Status: api.ReconciliationStatusFailed})
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	if page.Total != 1 || page.Runs[0].ID != "run-1" {
		t.Fatalf("failed list = %+v, want only run-1", page)
	}
}

// TestSQLite_RerunAfterFailedCompletes proves a failed day can be claimed again
// and finished successfully: the new attempt clears the old failure record and
// replaces the day's detail.
func TestSQLite_RerunAfterFailedCompletes(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()

	first, err := s.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-1")
	if err != nil {
		t.Fatalf("claim first: %v", err)
	}
	if err := s.FailReconciliation(ctx, first,
		string(api.ReconciliationFailureStoreFailed), "orders read down"); err != nil {
		t.Fatalf("fail first: %v", err)
	}

	second, err := s.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-2")
	if err != nil {
		t.Fatalf("claim rerun: %v", err)
	}
	report := api.ReconcileReport{Day: "2026-12-17", RunID: "run-2", Checked: 2, Mismatched: 0,
		Items: []string{"matched|order-1|100 cents", "matched|order-2|100 cents"}}
	if err := s.FinishReconciliation(ctx, second, report, nil); err != nil {
		t.Fatalf("finish rerun: %v", err)
	}

	row := runRow(t, db, "2026-12-17")
	if row.ID != "run-2" || row.Status != api.ReconciliationStatusDone || row.AttemptCount != 2 {
		t.Fatalf("rerun row = %+v, want run-2 attempt 2 done", row)
	}
	if row.FailureCode != "" || row.FailureSummary != "" {
		t.Fatalf("failure record = %q/%q, want cleared", row.FailureCode, row.FailureSummary)
	}
	if items := countItems(t, db, "2026-12-17"); items != 2 {
		t.Fatalf("items = %d, want 2 (old failed detail replaced)", items)
	}
}
