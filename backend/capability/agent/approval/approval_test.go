package approval

import (
	"context"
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

type stubPolicy struct {
	decision PolicyDecision
	err      error
	panics   bool
	calls    []PolicyRequest
}

func (p *stubPolicy) Decide(_ context.Context, req PolicyRequest) (PolicyDecision, error) {
	p.calls = append(p.calls, req)
	if p.panics {
		panic("policy exploded")
	}
	return p.decision, p.err
}

func TestClassifyReadWriteAndAlwaysNeverAutoExecute(t *testing.T) {
	ctx := context.Background()
	b := baseBinding()
	policy := &stubPolicy{decision: PolicyAllow}
	r, err := New(Deps{Policy: policy})
	if err != nil {
		t.Fatal(err)
	}
	// A read-only tool with approval=none executes without consulting policy.
	if decision, reason := r.Classify(ctx, b, ToolClass{Write: false, Approval: "none"}); decision != DecisionExecute || reason != "" {
		t.Fatalf("read none = %q %q", decision, reason)
	}
	if len(policy.calls) != 0 {
		t.Fatalf("policy consulted for approval=none: %+v", policy.calls)
	}
	// A write tool without an approval policy is denied even in a corrupt snapshot.
	if decision, reason := r.Classify(ctx, b, ToolClass{Write: true, Approval: "none"}); decision != DecisionDenied || reason == "" {
		t.Fatalf("write none = %q %q", decision, reason)
	}
	// "always" requires approval for read and write tools, regardless of policy allow.
	for _, write := range []bool{false, true} {
		if decision, _ := r.Classify(ctx, b, ToolClass{Write: write, Approval: "always"}); decision != DecisionPendingApproval {
			t.Fatalf("always write=%v = %q", write, decision)
		}
	}
	if len(policy.calls) != 0 {
		t.Fatalf("policy consulted for approval=always: %+v", policy.calls)
	}
	// Unknown approval mode is denied.
	if decision, _ := r.Classify(ctx, b, ToolClass{Write: false, Approval: "sometimes"}); decision != DecisionDenied {
		t.Fatalf("unknown approval = %q", decision)
	}
}

func TestClassifyByPolicyFailsClosedWithoutExplicitAllow(t *testing.T) {
	ctx := context.Background()
	b := baseBinding()
	// Missing policy must never auto-allow: explicit approval is required.
	noPolicy, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	for _, write := range []bool{false, true} {
		if decision, _ := noPolicy.Classify(ctx, b, ToolClass{Write: write, Approval: "by_policy"}); decision != DecisionPendingApproval {
			t.Fatalf("nil policy write=%v = %q, want pending_approval", write, decision)
		}
	}
	// A nil rule set also fails closed.
	var nilRules *T
	if decision, _ := nilRules.Classify(ctx, b, ToolClass{Write: true, Approval: "by_policy"}); decision != DecisionPendingApproval {
		t.Fatalf("nil rules = %q", decision)
	}

	allow := &stubPolicy{decision: PolicyAllow}
	allowRules, _ := New(Deps{Policy: allow})
	decision, _ := allowRules.Classify(ctx, b, ToolClass{Write: true, Approval: "by_policy"})
	if decision != DecisionExecute {
		t.Fatalf("explicit allow = %q, want execute", decision)
	}
	if len(allow.calls) != 1 || allow.calls[0].Binding != b || !allow.calls[0].Write {
		t.Fatalf("policy request = %+v", allow.calls)
	}

	require := &stubPolicy{decision: PolicyRequireApproval}
	requireRules, _ := New(Deps{Policy: require})
	if decision, _ := requireRules.Classify(ctx, b, ToolClass{Write: true, Approval: "by_policy"}); decision != DecisionPendingApproval {
		t.Fatalf("explicit require = %q", decision)
	}

	deny := &stubPolicy{decision: PolicyDeny}
	denyRules, _ := New(Deps{Policy: deny})
	if decision, reason := denyRules.Classify(ctx, b, ToolClass{Write: true, Approval: "by_policy"}); decision != DecisionDenied || reason == "" {
		t.Fatalf("explicit deny = %q %q", decision, reason)
	}

	// Errors, panics and unknown answers all fail closed as denials.
	for name, p := range map[string]*stubPolicy{
		"error":   {err: errors.New("policy backend unavailable")},
		"panic":   {panics: true},
		"unknown": {decision: PolicyDecision("maybe")},
	} {
		rules, _ := New(Deps{Policy: p})
		if decision, _ := rules.Classify(ctx, b, ToolClass{Write: false, Approval: "by_policy"}); decision != DecisionDenied {
			t.Errorf("%s policy = %q, want denied", name, decision)
		}
	}

	// A policy is never consulted for an invalid binding: it fails closed first.
	bad := b
	bad.CallDigest = ""
	called := &stubPolicy{decision: PolicyAllow}
	badRules, _ := New(Deps{Policy: called})
	if decision, _ := badRules.Classify(ctx, bad, ToolClass{Write: true, Approval: "by_policy"}); decision != DecisionDenied {
		t.Fatalf("invalid binding = %q, want denied", decision)
	}
	if len(called.calls) != 0 {
		t.Fatalf("policy consulted for invalid binding: %+v", called.calls)
	}
}
