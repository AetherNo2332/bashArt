package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/tx"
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

// TestSQLite_RerunFinishFailureKeepsRunningClaimAndRetakesAfterLease proves the
// latest-attempt-per-day rollback boundary: a finished batch A is overwritten by
// the same-day claim B; a finish whose audit callback fails rolls back only the
// done header, counts and items, leaving B running as attempt 2 with no restored
// previous batch. The claim is retaken after the lease expires and finishes
// cleanly.
func TestSQLite_RerunFinishFailureKeepsRunningClaimAndRetakesAfterLease(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedMarkerTable(t, db)

	// Batch A: a successful finished run.
	claimA, err := s.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-a")
	if err != nil {
		t.Fatalf("claim A: %v", err)
	}
	reportA := api.ReconcileReport{Day: "2026-12-17", RunID: "run-a", Checked: 1, Mismatched: 0,
		Items: []string{"matched|order-1|100 cents"}}
	if err := s.FinishReconciliation(ctx, claimA, reportA, marker(ctx)); err != nil {
		t.Fatalf("finish A: %v", err)
	}

	// Claim B overwrites A in its own committed transaction; its finish audit
	// append fails.
	claimB, err := s.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-b")
	if err != nil {
		t.Fatalf("claim B: %v", err)
	}
	reportB := api.ReconcileReport{Day: "2026-12-17", RunID: "run-b", Checked: 1, Mismatched: 1,
		Items: []string{"missing_order||prov-x has no local order"}}
	injected := errors.New("audit append failed")
	if err := s.FinishReconciliation(ctx, claimB, reportB, func(tx.Tx) error {
		return injected
	}); !errors.Is(err, injected) {
		t.Fatalf("finish B err = %v, want the injected failure", err)
	}

	// Residual: B stays running as attempt 2, counts and failure record cleared,
	// A's batch and its items are gone, and no second marker row was written.
	row := runRow(t, db, "2026-12-17")
	if row.ID != "run-b" || row.Status != api.ReconciliationStatusRunning || row.AttemptCount != 2 {
		t.Fatalf("residual row = %+v, want run-b running attempt 2", row)
	}
	if row.Checked != 0 || row.Mismatched != 0 || !row.FinishedAt.IsZero() || row.FailureCode != "" {
		t.Fatalf("residual row = %+v, want cleared counts and failure record", row)
	}
	if old, err := s.FindReconciliationRun(ctx, "run-a"); err != nil || old.ID != "" {
		t.Fatalf("FindReconciliationRun(run-a) = %+v, err %v, want the zero run", old, err)
	}
	if items := countItems(t, db, "2026-12-17"); items != 0 {
		t.Fatalf("items = %d, want 0 (neither A's nor B's detail)", items)
	}
	if markers := countMarkers(t, db); markers != 1 {
		t.Fatalf("markers = %d, want only A's commit marker", markers)
	}

	// Lapse B's lease: the next claimant retakes the row and finishes cleanly.
	past := fixedClock.Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx,
		`UPDATE payment_reconciliation_runs SET lease_expires_at = ? WHERE day = ?`, past, "2026-12-17"); err != nil {
		t.Fatalf("lapse lease: %v", err)
	}
	claimC, err := s.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-c")
	if err != nil {
		t.Fatalf("claim takeover: %v", err)
	}
	reportC := api.ReconcileReport{Day: "2026-12-17", RunID: "run-c", Checked: 1, Mismatched: 0,
		Items: []string{"matched|order-2|100 cents"}}
	markerC := func(txn tx.Tx) error {
		_, err := txn.Exec(ctx, `INSERT INTO payment_test_markers (id, note) VALUES (?, ?)`, "m-c", "audited")
		return err
	}
	if err := s.FinishReconciliation(ctx, claimC, reportC, markerC); err != nil {
		t.Fatalf("finish takeover claim: %v", err)
	}
	row = runRow(t, db, "2026-12-17")
	if row.ID != "run-c" || row.Status != api.ReconciliationStatusDone || row.AttemptCount != 3 ||
		row.Checked != 1 || row.Mismatched != 0 {
		t.Fatalf("finished takeover row = %+v, want done attempt 3", row)
	}
	if items := countItems(t, db, "2026-12-17"); items != 1 {
		t.Fatalf("items = %d, want C's one item", items)
	}
	if markers := countMarkers(t, db); markers != 2 {
		t.Fatalf("markers = %d, want A's and C's commit markers", markers)
	}
}
