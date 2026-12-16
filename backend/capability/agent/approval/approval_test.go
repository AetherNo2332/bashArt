package approval

import (
	"errors"
	"testing"
	"time"
)

func baseBinding() Binding {
	return Binding{
		OwnerUserID: "alice", RunID: "run_01", OperationID: "op_01",
		TargetKind: "node", TargetID: "node_7",
		DefinitionID: "def_canvas", DefinitionVersion: 2,
		ToolName: "canvas.node.set", ToolVersion: 1,
		CallDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
}

func mustRules(t *testing.T) *T {
	t.Helper()
	r, err := New(Deps{})
	if err != nil || r == nil {
		t.Fatalf("New: %v", err)
	}
	return r
}

func TestDigestBindsEveryFieldAndRejectsIncompleteBindings(t *testing.T) {
	r := mustRules(t)
	base := baseBinding()
	d0, err := r.Digest(base)
	if err != nil || len(d0) != 64 {
		t.Fatalf("Digest: %q %v", d0, err)
	}
	d1, _ := r.Digest(base)
	if d0 != d1 {
		t.Fatal("Digest is not deterministic")
	}
	changes := map[string]func(*Binding){
		"owner":              func(b *Binding) { b.OwnerUserID = "bob" },
		"run":                func(b *Binding) { b.RunID = "run_02" },
		"operation":          func(b *Binding) { b.OperationID = "op_02" },
		"target kind":        func(b *Binding) { b.TargetKind = "slot" },
		"target id":          func(b *Binding) { b.TargetID = "node_8" },
		"definition id":      func(b *Binding) { b.DefinitionID = "def_other" },
		"definition version": func(b *Binding) { b.DefinitionVersion = 3 },
		"tool name":          func(b *Binding) { b.ToolName = "canvas.node.delete" },
		"tool version":       func(b *Binding) { b.ToolVersion = 2 },
		"call digest":        func(b *Binding) { b.CallDigest = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" },
	}
	for name, mutate := range changes {
		b := baseBinding()
		mutate(&b)
		d, err := r.Digest(b)
		if err != nil {
			t.Errorf("%s: Digest: %v", name, err)
			continue
		}
		if d == d0 {
			t.Errorf("%s change produced the same binding digest", name)
		}
	}
	invalid := map[string]func(*Binding){
		"empty owner":         func(b *Binding) { b.OwnerUserID = "" },
		"empty run":           func(b *Binding) { b.RunID = "" },
		"empty operation":     func(b *Binding) { b.OperationID = "" },
		"empty target kind":   func(b *Binding) { b.TargetKind = "" },
		"empty target id":     func(b *Binding) { b.TargetID = "" },
		"empty definition":    func(b *Binding) { b.DefinitionID = "" },
		"empty tool name":     func(b *Binding) { b.ToolName = "" },
		"empty call digest":   func(b *Binding) { b.CallDigest = "" },
		"zero definition ver": func(b *Binding) { b.DefinitionVersion = 0 },
		"zero tool ver":       func(b *Binding) { b.ToolVersion = 0 },
	}
	for name, mutate := range invalid {
		b := baseBinding()
		mutate(&b)
		if _, err := r.Digest(b); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
}

func TestCheckAuthorizesOnlyExactApprovedUnexpiredDecision(t *testing.T) {
	r := mustRules(t)
	b := baseBinding()
	digest, _ := r.Digest(b)
	now := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
	decision := Decision{
		ApprovalID: "appr_01", OwnerUserID: "alice", BindingDigest: digest,
		Approved: true, DecidedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour),
	}
	if err := r.Check(b, decision, now); err != nil {
		t.Fatalf("exact approved decision rejected: %v", err)
	}
	// Repeating Check with the same decision is stable (idempotent read rule).
	for i := 0; i < 3; i++ {
		if err := r.Check(b, decision, now); err != nil {
			t.Fatalf("repeat Check %d: %v", i, err)
		}
	}

	denied := decision
	denied.Approved = false
	if err := r.Check(b, denied, now); !errors.Is(err, ErrDenied) {
		t.Fatalf("deny must fail closed: %v", err)
	}
	expired := decision
	if err := r.Check(b, expired, decision.ExpiresAt); !errors.Is(err, ErrExpired) {
		t.Fatalf("approval at exact expiry must be expired: %v", err)
	}
	justBefore := decision.ExpiresAt.Add(-time.Nanosecond)
	if err := r.Check(b, expired, justBefore); err != nil {
		t.Fatalf("approval before expiry must pass: %v", err)
	}

	// Changed arguments (call digest) invalidate the earlier approval.
	changedArgs := b
	changedArgs.CallDigest = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	if err := r.Check(changedArgs, decision, now); !errors.Is(err, ErrMismatch) {
		t.Fatalf("changed args must mismatch: %v", err)
	}
	changedTool := b
	changedTool.ToolVersion = 2
	if err := r.Check(changedTool, decision, now); !errors.Is(err, ErrMismatch) {
		t.Fatalf("changed tool version must mismatch: %v", err)
	}
	// Another account's decision can never authorize this binding.
	otherOwner := decision
	otherOwner.OwnerUserID = "bob"
	if err := r.Check(b, otherOwner, now); !errors.Is(err, ErrMismatch) {
		t.Fatalf("cross-account decision must mismatch: %v", err)
	}

	missingID := decision
	missingID.ApprovalID = ""
	if err := r.Check(b, missingID, now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing approval id must be invalid: %v", err)
	}
	missingDecided := decision
	missingDecided.DecidedAt = time.Time{}
	if err := r.Check(b, missingDecided, now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing decided_at must be invalid: %v", err)
	}
}
