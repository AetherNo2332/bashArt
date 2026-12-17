// Package approval holds the pure decision-binding rules of the agent approval
// ledger: the binding covers owner, run, operation, target, definition, tool
// version and the call digest. The durable ledger (idempotent decisions,
// expiry records, cross-account reads) is owned by capability/agent/store and is
// wired only when the Task execution dependency exists.
package approval

import (
	"context"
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

// PolicyDecision is the explicit outcome a by_policy rule returns for one
// frozen call.
type PolicyDecision string

const (
	// PolicyAllow lets this exact call execute without a human approval.
	PolicyAllow PolicyDecision = "allow"
	// PolicyRequireApproval asks for a durable, exactly bound approval row.
	PolicyRequireApproval PolicyDecision = "require_approval"
	// PolicyDeny refuses the call; nothing is dispatched and no approval row
	// is created.
	PolicyDeny PolicyDecision = "deny"
)

// Tool-batch decision values shared with the worker protocol.
const (
	DecisionExecute         = "execute"
	DecisionPendingApproval = "pending_approval"
	DecisionDenied          = "denied"
)

// PolicyRequest is everything a by_policy rule may decide over: the trusted,
// complete call binding and the frozen tool's write flag. Model input reaches
// it only through the already canonicalised CallDigest.
type PolicyRequest struct {
	Binding Binding
	Write   bool
}

// Policy is the fail-closed by_policy port. Assembly injects it through Deps;
// there is no global policy. A nil Policy never allows a by_policy call: the
// executor falls back to an explicit human approval. An error, panic or
// unknown decision is treated as a denial.
type Policy interface {
	Decide(ctx context.Context, req PolicyRequest) (PolicyDecision, error)
}

// ToolClass is the frozen approval declaration of one tool.
type ToolClass struct {
	Write    bool
	Approval string
}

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

// Deps is the complete dependency statement. Policy is the only external rule
// for by_policy tools; nil means "no by_policy rule is configured", which
// requires explicit approval rather than silently allowing the call.
type Deps struct {
	Policy Policy
}

// T is the immutable rule set.
type T struct {
	policy Policy
}

// New returns the pure approval-binding rule set.
func New(deps Deps) (*T, error) {
	return &T{policy: deps.Policy}, nil
}

// Classify returns the single fail-closed classification of one frozen tool
// call. Only a read-only tool declaring approval=none executes without a
// decision. A write tool without an approval policy is denied even if a
// corrupted snapshot claims it is harmless. "always" requires an explicit
// approval regardless of any policy. "by_policy" asks the injected Policy:
// a missing policy requires explicit approval, an explicit allow executes, and
// deny, an error, a panic or an unknown answer denies. The second return value
// is a safe operator-facing reason for denials.
func (t *T) Classify(ctx context.Context, b Binding, class ToolClass) (string, string) {
	switch class.Approval {
	case "none":
		if class.Write {
			return DecisionDenied, "write tool requires an approval policy"
		}
		return DecisionExecute, ""
	case "always":
		return DecisionPendingApproval, ""
	case "by_policy":
		if t == nil || t.policy == nil {
			// Fail closed: no policy source means the user must decide.
			return DecisionPendingApproval, ""
		}
		if _, err := t.Digest(b); err != nil {
			return DecisionDenied, "approval binding is invalid"
		}
		decision, err := t.decidePolicy(ctx, PolicyRequest{Binding: b, Write: class.Write})
		if err != nil {
			return DecisionDenied, "approval policy could not decide the call"
		}
		switch decision {
		case PolicyAllow:
			return DecisionExecute, ""
		case PolicyRequireApproval:
			return DecisionPendingApproval, ""
		case PolicyDeny:
			return DecisionDenied, "approval policy denied the call"
		default:
			return DecisionDenied, "approval policy returned an unknown decision"
		}
	default:
		return DecisionDenied, "tool has an unknown approval policy"
	}
}

// decidePolicy isolates the injected policy so a panic fails closed as a
// denial instead of taking down the worker.
func (t *T) decidePolicy(ctx context.Context, req PolicyRequest) (decision PolicyDecision, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			decision, err = PolicyDeny, fmt.Errorf("%w: approval policy panicked", ErrInvalid)
		}
	}()
	return t.policy.Decide(ctx, req)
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
