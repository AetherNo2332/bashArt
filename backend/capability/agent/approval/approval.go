// Package approval holds the pure decision-binding rules of the agent approval
// ledger: the binding covers owner, run, operation, target, definition, tool
// version and the call digest. The durable ledger (idempotent decisions,
// expiry records, cross-account reads) is owned by capability/agent/store and is
// wired only when the Task execution dependency exists.
package approval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Classified approval-binding failures. Every one means the call must not run.
var (
	ErrInvalid  = errors.New("agent/approval: invalid binding or decision")
	ErrMismatch = errors.New("agent/approval: decision does not bind this exact owner and call")
	ErrDenied   = errors.New("agent/approval: call was denied")
	ErrExpired  = errors.New("agent/approval: approval has expired")
)

// Binding is every fact an approval is bound to. A change to any field changes
// the digest and therefore invalidates every earlier decision.
type Binding struct {
	OwnerUserID       string `json:"owner_user_id"`
	RunID             string `json:"run_id"`
	OperationID       string `json:"operation_id"`
	TargetKind        string `json:"target_kind"`
	TargetID          string `json:"target_id"`
	DefinitionID      string `json:"definition_id"`
	DefinitionVersion int    `json:"definition_version"`
	ToolName          string `json:"tool_name"`
	ToolVersion       int    `json:"tool_version"`
	CallDigest        string `json:"call_digest"`
}

// Decision is the persisted approve/deny fact. BindingDigest is the digest of
// the Binding the user decided; storing just an ApprovalID is not enough.
type Decision struct {
	ApprovalID    string    `json:"approval_id"`
	OwnerUserID   string    `json:"owner_user_id"`
	BindingDigest string    `json:"binding_digest"`
	Approved      bool      `json:"approved"`
	DecidedAt     time.Time `json:"decided_at"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// Deps is an explicit empty dependency statement: the rules are pure.
type Deps struct{}

// T is the immutable rule set.
type T struct{}

// New returns the pure approval-binding rule set.
func New(deps Deps) (*T, error) {
	_ = deps
	return &T{}, nil
}

// Digest is the single binding fingerprint. It is deterministic over the
// canonical JSON of every binding field, so any change of owner, run,
// operation, target, definition, tool version or call digest changes it.
func (t *T) Digest(b Binding) (string, error) {
	if strings.TrimSpace(b.OwnerUserID) == "" || strings.TrimSpace(b.RunID) == "" ||
		strings.TrimSpace(b.OperationID) == "" || strings.TrimSpace(b.TargetKind) == "" ||
		strings.TrimSpace(b.TargetID) == "" || strings.TrimSpace(b.DefinitionID) == "" ||
		strings.TrimSpace(b.ToolName) == "" || strings.TrimSpace(b.CallDigest) == "" {
		return "", fmt.Errorf("%w: every binding field is required", ErrInvalid)
	}
	if b.DefinitionVersion < 1 || b.ToolVersion < 1 {
		return "", fmt.Errorf("%w: definition_version and tool_version must be >= 1", ErrInvalid)
	}
	body, err := json.Marshal(b)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

// Check reports whether the decision authorizes this exact call at now.
// Deny, expiry (now >= ExpiresAt), a changed call/owner, or a missing decision
// field all fail closed; an approved, unexpired decision bound to the same
// digest passes repeatedly (idempotence is a storage rule on top of this).
func (t *T) Check(b Binding, d Decision, now time.Time) error {
	if t == nil {
		return fmt.Errorf("%w: nil rules", ErrInvalid)
	}
	digest, err := t.Digest(b)
	if err != nil {
		return err
	}
	if strings.TrimSpace(d.ApprovalID) == "" || d.DecidedAt.IsZero() {
		return fmt.Errorf("%w: approval id and decided_at are required", ErrInvalid)
	}
	if d.OwnerUserID != b.OwnerUserID || d.BindingDigest != digest {
		return fmt.Errorf("%w: owner or binding digest differs", ErrMismatch)
	}
	if !d.Approved {
		return ErrDenied
	}
	if !d.ExpiresAt.IsZero() && !now.Before(d.ExpiresAt) {
		return ErrExpired
	}
	return nil
}
