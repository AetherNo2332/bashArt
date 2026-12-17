package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func testApproval(id, owner, runID, operationID string, now time.Time) Approval {
	return Approval{
		ID: id, OwnerUserID: owner, RunID: runID, OperationID: operationID,
		TargetKind: "node", TargetID: "node_7", DefinitionID: "def_canvas", DefinitionVersion: 2,
		ToolName: "canvas.node.set", ToolVersion: 1,
		CallDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", BindingDigest: "binding-" + id,
		Summary: "set title", ExpiresAt: now.Add(time.Hour),
	}
}

func TestApprovalLedgerBindingsIdempotentDecisionsAndGate(t *testing.T) {
	s, db, now := newTestStore(t)
	ctx := context.Background()
	a1 := testApproval("appr_01", "alice", "run_01", "op_01", now)
	if _, err := s.CreateApproval(ctx, a1); err != nil {
		t.Fatalf("CreateApproval: %v", err)
	}
	if _, err := s.GetApproval(ctx, "bob", "appr_01"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner get must be not found: %v", err)
	}
	// (run_id, operation_id) is a unique operation slot.
	dup := a1
	dup.ID = "appr_dup"
	if _, err := s.CreateApproval(ctx, dup); err == nil {
		t.Fatal("duplicate run/operation approval must fail")
	}
	if _, err := s.CheckApproval(ctx, "alice", "appr_01", a1.BindingDigest, now); !errors.Is(err, ErrApprovalPending) {
		t.Fatalf("pending approval must not authorize: %v", err)
	}
	approved, err := s.DecideApproval(ctx, "alice", "appr_01", "approve", "idem-decide-1")
	if err != nil || approved.Status != "approved" || approved.DecidedAt == nil || approved.DecidedBy != "alice" {
		t.Fatalf("approve: %+v %v", approved, err)
	}
	// Repeating the same decision is idempotent (one decision row).
	replay, err := s.DecideApproval(ctx, "alice", "appr_01", "approve", "idem-decide-1")
	if err != nil || replay.Status != "approved" {
		t.Fatalf("idempotent decision replay: %+v %v", replay, err)
	}
	if got := countRows(t, db, "agent_approval_decisions"); got != 1 {
		t.Fatalf("decision rows = %d, want 1", got)
	}
	if _, err := s.DecideApproval(ctx, "alice", "appr_01", "deny", "idem-decide-2"); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting later decision must be refused: %v", err)
	}
	if _, err := s.CheckApproval(ctx, "alice", "appr_01", a1.BindingDigest, now); err != nil {
		t.Fatalf("exact approved decision rejected: %v", err)
	}
	if _, err := s.CheckApproval(ctx, "alice", "appr_01", "other-call-digest", now); !errors.Is(err, ErrApprovalMismatch) {
		t.Fatalf("changed arguments must mismatch: %v", err)
	}
	if _, err := s.CheckApproval(ctx, "alice", "appr_01", a1.BindingDigest, a1.ExpiresAt); !errors.Is(err, ErrApprovalExpired) {
		t.Fatalf("exact expiry must be expired: %v", err)
	}
	if _, err := s.CheckApproval(ctx, "bob", "appr_01", a1.BindingDigest, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account check must be not found: %v", err)
	}
	if _, err := s.DecideApproval(ctx, "bob", "appr_01", "approve", "idem-bob"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account decision must be not found: %v", err)
	}

	// Deny never authorizes and cannot be flipped later.
	a2 := testApproval("appr_02", "alice", "run_01", "op_02", now)
	if _, err := s.CreateApproval(ctx, a2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideApproval(ctx, "alice", "appr_02", "deny", "idem-deny"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckApproval(ctx, "alice", "appr_02", a2.BindingDigest, now); !errors.Is(err, ErrApprovalDenied) {
		t.Fatalf("denied must not execute: %v", err)
	}
	if _, err := s.DecideApproval(ctx, "alice", "appr_02", "approve", "idem-after-deny"); !errors.Is(err, ErrConflict) {
		t.Fatalf("deny cannot be reversed: %v", err)
	}

	// An approval already at expiry is marked expired and cannot be approved.
	a3 := testApproval("appr_03", "alice", "run_01", "op_03", now)
	a3.ExpiresAt = now
	if _, err := s.CreateApproval(ctx, a3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideApproval(ctx, "alice", "appr_03", "approve", "idem-expired"); !errors.Is(err, ErrApprovalExpired) {
		t.Fatalf("expired approval decision: %v", err)
	}
	got, err := s.GetApproval(ctx, "alice", "appr_03")
	if err != nil || got.Status != "expired" {
		t.Fatalf("expired approval status: %+v %v", got, err)
	}
	if _, err := s.DecideApproval(ctx, "alice", "appr_03", "approve", "idem-expired-2"); !errors.Is(err, ErrApprovalExpired) {
		t.Fatalf("deciding an expired approval: %v", err)
	}

	list, err := s.ListRunApprovals(ctx, "alice", "run_01")
	if err != nil || len(list) != 3 {
		t.Fatalf("run approvals = %d %v", len(list), err)
	}
	if got, _ := s.ListRunApprovals(ctx, "bob", "run_01"); len(got) != 0 {
		t.Fatal("approvals leaked across accounts")
	}
}

func TestReceiptJournalIntentBeforeResultAndRecoveryReconciliation(t *testing.T) {
	s, db, _ := newTestStore(t)
	ctx := context.Background()
	intent := Receipt{
		OperationKey: "opkey-1", OwnerUserID: "alice", RunID: "run_01", CallID: "call_01",
		ToolName: "canvas.node.set", ToolVersion: 1, RequestDigest: "dd-1",
		IntentJSON: `{"node":"node_7","value":"x"}`,
	}
	first, created, err := s.BeginReceipt(ctx, intent)
	if err != nil || !created || first.Status != "intent" {
		t.Fatalf("BeginReceipt: %+v created=%v %v", first, created, err)
	}
	if countRows(t, db, "agent_receipts") != 1 {
		t.Fatal("intent row not written")
	}
	// Retry after a crash before the side effect: same intent, created=false.
	again, created, err := s.BeginReceipt(ctx, intent)
	if err != nil || created || again.Status != "intent" || again.OperationKey != "opkey-1" {
		t.Fatalf("BeginReceipt retry: %+v created=%v %v", again, created, err)
	}
	// Same key with a different request digest is a conflict.
	changed := intent
	changed.RequestDigest = "dd-changed"
	if _, _, err := s.BeginReceipt(ctx, changed); !errors.Is(err, ErrConflict) {
		t.Fatalf("different request on same key: %v", err)
	}
	// A second operation key for the same (run, call) is a conflict.
	otherKey := intent
	otherKey.OperationKey = "opkey-2"
	if _, _, err := s.BeginReceipt(ctx, otherKey); !errors.Is(err, ErrConflict) {
		t.Fatalf("second operation key for same run/call: %v", err)
	}
	if _, err := s.GetReceipt(ctx, "bob", "opkey-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner receipt read: %v", err)
	}
	if _, err := s.CompleteReceipt(ctx, "bob", "opkey-1", `{"ok":true}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner receipt completion: %v", err)
	}

	// Recovery: the intent is pending; once the owner-domain result is found by
	// the stable operation key, completion stores it under the same receipt.
	pending, err := s.ListPendingReceipts(ctx, "alice", "run_01")
	if err != nil || len(pending) != 1 || pending[0].OperationKey != "opkey-1" {
		t.Fatalf("pending receipts: %+v %v", pending, err)
	}
	done, err := s.CompleteReceipt(ctx, "alice", "opkey-1", `{"ok":true}`)
	if err != nil || done.Status != "succeeded" || done.ResultJSON != `{"ok":true}` {
		t.Fatalf("CompleteReceipt: %+v %v", done, err)
	}
	// Repeated completion returns the first stored result (idempotent).
	replay, err := s.CompleteReceipt(ctx, "alice", "opkey-1", `{"ok":false}`)
	if err != nil || replay.Status != "succeeded" || replay.ResultJSON != `{"ok":true}` {
		t.Fatalf("receipt completion replay: %+v %v", replay, err)
	}
	if _, err := s.FailReceipt(ctx, "alice", "opkey-1", "err"); !errors.Is(err, ErrConflict) {
		t.Fatalf("succeeded receipt cannot fail later: %v", err)
	}
	if got, _ := s.ListPendingReceipts(ctx, "alice", "run_01"); len(got) != 0 {
		t.Fatalf("settled receipt still pending: %+v", got)
	}

	// Failed receipts cannot be completed, and are owner-scoped.
	failed := Receipt{
		OperationKey: "opkey-3", OwnerUserID: "alice", RunID: "run_01", CallID: "call_03",
		ToolName: "canvas.node.set", ToolVersion: 1, RequestDigest: "dd-3", IntentJSON: `{}`,
	}
	if _, _, err := s.BeginReceipt(ctx, failed); err != nil {
		t.Fatal(err)
	}
	if r, err := s.FailReceipt(ctx, "alice", "opkey-3", `{"error":"denied"}`); err != nil || r.Status != "failed" {
		t.Fatalf("FailReceipt: %+v %v", r, err)
	}
	if _, err := s.CompleteReceipt(ctx, "alice", "opkey-3", `{"ok":true}`); !errors.Is(err, ErrConflict) {
		t.Fatalf("failed receipt must not complete: %v", err)
	}
}

func TestApprovalGateFailsClosedForRevokedUnknownOrIncompleteApproval(t *testing.T) {
	s, db, now := newTestStore(t)
	ctx := context.Background()
	for _, status := range []string{"revoked", "canceled", "unknown"} {
		a := testApproval("appr_"+status, "alice", "run_"+status, "op_"+status, now)
		if _, err := s.CreateApproval(ctx, a); err != nil {
			t.Fatalf("create %s: %v", status, err)
		}
		if _, err := s.DecideApproval(ctx, "alice", a.ID, "approve", "idem-"+status); err != nil {
			t.Fatalf("approve %s: %v", status, err)
		}
		// Simulate an execution-time revocation: the row keeps its approved
		// binding fields and digest, but its status no longer authorizes.
		if _, err := db.ExecContext(ctx, `UPDATE agent_approvals SET status=? WHERE id=?`, status, a.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CheckApproval(ctx, "alice", a.ID, a.BindingDigest, now); !errors.Is(err, ErrApprovalDenied) {
			t.Fatalf("status %q gate = %v, want ErrApprovalDenied", status, err)
		}
	}
	// An approved row without a decision timestamp is not a valid approval.
	a := testApproval("appr_no_decided_at", "alice", "run_nd", "op_nd", now)
	if _, err := s.CreateApproval(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideApproval(ctx, "alice", a.ID, "approve", "idem-no-decided"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE agent_approvals SET decided_at=NULL WHERE id=?`, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckApproval(ctx, "alice", a.ID, a.BindingDigest, now); !errors.Is(err, ErrApprovalMismatch) {
		t.Fatalf("approved row without decided_at = %v, want ErrApprovalMismatch", err)
	}
}

func TestReceiptSameKeyRejectsChangedToolIdentityAndTerminalTransitionIsExclusive(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	intent := Receipt{
		OperationKey: "opkey-identity", OwnerUserID: "alice", RunID: "run_identity", CallID: "call_identity",
		ToolName: "canvas.node.set", ToolVersion: 1, RequestDigest: "dd-identity", IntentJSON: `{}`,
	}
	if _, created, err := s.BeginReceipt(ctx, intent); err != nil || !created {
		t.Fatalf("BeginReceipt: created=%v err=%v", created, err)
	}
	for name, mutate := range map[string]func(*Receipt){
		"tool name":    func(r *Receipt) { r.ToolName = "canvas.node.delete" },
		"tool version": func(r *Receipt) { r.ToolVersion = 2 },
		"run":          func(r *Receipt) { r.RunID = "run_other" },
		"call":         func(r *Receipt) { r.CallID = "call_other" },
		"args digest":  func(r *Receipt) { r.RequestDigest = "dd-other" },
	} {
		changed := intent
		mutate(&changed)
		if _, _, err := s.BeginReceipt(ctx, changed); !errors.Is(err, ErrConflict) {
			t.Errorf("%s change on same operation key = %v, want ErrConflict", name, err)
		}
	}
	// Concurrent terminal writers: exactly one terminal outcome may win.
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, 2)
	for i, write := range []func() error{
		func() error {
			_, err := s.CompleteReceipt(ctx, "alice", intent.OperationKey, `{"call_id":"call_identity","status":"ok"}`)
			return err
		},
		func() error {
			_, err := s.FailReceipt(ctx, "alice", intent.OperationKey, `{"call_id":"call_identity","status":"error"}`)
			return err
		},
	} {
		wg.Add(1)
		go func(i int, write func() error) {
			defer wg.Done()
			<-start
			errs[i] = write()
		}(i, write)
	}
	close(start)
	wg.Wait()
	wins, conflicts := 0, 0
	for _, err := range errs {
		if err == nil {
			wins++
		} else if errors.Is(err, ErrConflict) {
			conflicts++
		} else {
			t.Fatalf("terminal race error = %v", err)
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("terminal race wins=%d conflicts=%d", wins, conflicts)
	}
	got, err := s.GetReceipt(ctx, "alice", intent.OperationKey)
	if err != nil || (got.Status != "succeeded" && got.Status != "failed") {
		t.Fatalf("terminal receipt = %+v err=%v", got, err)
	}
}
