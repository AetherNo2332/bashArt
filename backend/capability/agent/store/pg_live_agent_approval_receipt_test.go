//go:build pg_live

package store

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPG_Live_AgentApprovalLedger(t *testing.T) {
	s, db, now := openPGAgentStore(t)
	ctx := context.Background()
	a := testApproval("appr_pg_1", "alice", "run_pg", "op_pg", now)
	if _, err := s.CreateApproval(ctx, a); err != nil {
		t.Fatalf("CreateApproval: %v", err)
	}
	// Two concurrent identical decisions: both succeed and only one decision row
	// exists (idempotent decision).
	var wg sync.WaitGroup
	start := make(chan struct{})
	var okCount, failCount atomic.Int32
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			got, err := s.DecideApproval(ctx, "alice", "appr_pg_1", "approve", "pg-idem-same")
			if err != nil {
				failCount.Add(1)
				return
			}
			if got.Status == "approved" {
				okCount.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if okCount.Load() != 2 || failCount.Load() != 0 {
		t.Fatalf("concurrent identical decisions: ok=%d fail=%d", okCount.Load(), failCount.Load())
	}
	var decisions int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_approval_decisions`).Scan(&decisions); err != nil {
		t.Fatal(err)
	}
	if decisions != 1 {
		t.Fatalf("decision rows = %d, want 1", decisions)
	}
	if _, err := s.CheckApproval(ctx, "alice", "appr_pg_1", a.BindingDigest, now); err != nil {
		t.Fatalf("approved gate: %v", err)
	}
	if _, err := s.CheckApproval(ctx, "alice", "appr_pg_1", "wrong-digest", now); !errors.Is(err, ErrApprovalMismatch) {
		t.Fatalf("binding mismatch: %v", err)
	}
	if _, err := s.CheckApproval(ctx, "alice", "appr_pg_1", a.BindingDigest, a.ExpiresAt); !errors.Is(err, ErrApprovalExpired) {
		t.Fatalf("expired gate: %v", err)
	}
	if _, err := s.CheckApproval(ctx, "bob", "appr_pg_1", a.BindingDigest, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account gate: %v", err)
	}
	// Competing conflicting decisions: exactly one outcome can win.
	other := testApproval("appr_pg_2", "alice", "run_pg", "op_pg_2", now)
	if _, err := s.CreateApproval(ctx, other); err != nil {
		t.Fatal(err)
	}
	start2 := make(chan struct{})
	var approved, denied, conflicts atomic.Int32
	for _, dec := range []string{"approve", "deny"} {
		wg.Add(1)
		go func(dec string) {
			defer wg.Done()
			<-start2
			got, err := s.DecideApproval(ctx, "alice", "appr_pg_2", dec, "pg-idem-"+dec)
			if err != nil {
				if errors.Is(err, ErrConflict) {
					conflicts.Add(1)
				}
				return
			}
			if got.Status == "approved" {
				approved.Add(1)
			} else if got.Status == "denied" {
				denied.Add(1)
			}
		}(dec)
	}
	close(start2)
	wg.Wait()
	if approved.Load()+denied.Load() != 1 || conflicts.Load() != 1 {
		t.Fatalf("competing decisions: approved=%d denied=%d conflicts=%d", approved.Load(), denied.Load(), conflicts.Load())
	}
}

func TestPG_Live_AgentReceiptConcurrentBeginAndComplete(t *testing.T) {
	s, db, _ := openPGAgentStore(t)
	ctx := context.Background()
	in := Receipt{
		OperationKey: "pg-op-1", OwnerUserID: "alice", RunID: "run_pg", CallID: "call_pg_1",
		ToolName: "canvas.node.set", ToolVersion: 1, RequestDigest: "pg-dd-1", IntentJSON: `{"x":1}`,
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	createdCount := atomic.Int32{}
	results := make([]Receipt, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			r, created, err := s.BeginReceipt(ctx, in)
			if created {
				createdCount.Add(1)
			}
			results[i], errs[i] = r, err
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("BeginReceipt %d: %v", i, err)
		}
		if results[i].OperationKey != in.OperationKey {
			t.Fatalf("BeginReceipt %d returned %+v", i, results[i])
		}
	}
	if createdCount.Load() != 1 {
		t.Fatalf("created count = %d, want 1", createdCount.Load())
	}
	var rows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_receipts`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("receipt rows = %d err=%v", rows, err)
	}
	pending, err := s.ListPendingReceipts(ctx, "alice", "run_pg")
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending after intent: %+v %v", pending, err)
	}
	done, err := s.CompleteReceipt(ctx, "alice", in.OperationKey, `{"applied":true}`)
	if err != nil || done.Status != "succeeded" || done.ResultJSON != `{"applied":true}` {
		t.Fatalf("complete: %+v %v", done, err)
	}
	if pending, _ := s.ListPendingReceipts(ctx, "alice", "run_pg"); len(pending) != 0 {
		t.Fatalf("receipt still pending: %+v", pending)
	}
	if _, err := s.CompleteReceipt(ctx, "bob", in.OperationKey, `{}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account complete: %v", err)
	}
}
