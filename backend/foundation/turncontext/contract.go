// Package turncontext is the neutral read-only context-provider contract
// consumed by the Go AgentWorker platform and implemented by business domains.
// Ordering, budgets, dedupe and trimming live in the Node worker; Go domains
// only authorize and read their own context. It has no IO and imports no
// business domain.
package turncontext

import (
	"context"
	"errors"
	"fmt"
)

// Requirement declares whether a provider must succeed for the step to run.
type Requirement uint8

const (
	// Required means: a failure, missing output or over-budget fragment stops
	// the step. No partial result is returned.
	Required Requirement = iota
	// Optional means: failure or over-budget output is recorded as Omitted and
	// the remaining providers still run.
	Optional
)

// ScopeRef identifies the business scope a turn belongs to. It is a value,
// never an authorization grant.
type ScopeRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Selection is one user selection carried in the read-only Turn snapshot. It
// only positions the fetch; it never grants access to the selected object.
type Selection struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

// Turn is the immutable input snapshot of one step. Owners and scopes are
// copied from the server-side run; providers authorize the read through their
// own trusted ports (they must not treat selections as permission).
type Turn struct {
	RunID       string      `json:"run_id"`
	SessionID   string      `json:"session_id"`
	OwnerUserID string      `json:"owner_user_id"`
	Scope       ScopeRef    `json:"scope"`
	Selections  []Selection `json:"selections,omitempty"`
	StepIndex   int         `json:"step_index"`
}

// Fragment is one context value returned by a provider. Key (default ID) is
// the dedupe identity across providers and across restored attempts. Tokens is
// the provider's declared cost used for the step budget.
type Fragment struct {
	ID       string `json:"id"`
	Key      string `json:"key,omitempty"`
	Provider string `json:"provider,omitempty"`
	Title    string `json:"title,omitempty"`
	Text     string `json:"text"`
	Tokens   int    `json:"tokens"`
}

// Provider is implemented by the domain that owns the context. It must be
// read-only, retryable and side-effect free; it must authorize by caller's
// scope and fail closed.
type Provider interface {
	Name() string
	Requirement() Requirement
	Fetch(ctx context.Context, turn Turn) ([]Fragment, error)
}

// Omitted reason values. They are class strings, not free text.
const (
	ReasonOptionalError = "optional_error"
	ReasonOverBudget    = "over_budget"
	ReasonDuplicate     = "duplicate"
)

// Omitted records why one fragment/provider output did not enter Result.
type Omitted struct {
	Provider string `json:"provider"`
	Key      string `json:"key,omitempty"`
	Reason   string `json:"reason"`
}

// Result is the ordered, budgeted output of one runner pass.
type Result struct {
	Fragments []Fragment `json:"fragments"`
	Omitted   []Omitted  `json:"omitted"`
	Limit     int        `json:"limit"`
	Used      int        `json:"used"`
}

// Classified runner failures.
var (
	ErrInvalid         = errors.New("agentcontext: invalid input")
	ErrRequiredMissing = errors.New("agentcontext: required context missing")
	ErrBudgetExceeded  = errors.New("agentcontext: required context exceeds budget")
	ErrProviderFailed  = errors.New("agentcontext: required provider failed")
)

// ProviderFailure names the provider, its declared position and the cause.
// It is returned for every required-provider failure (including missing
// output and over-budget) and never carries business prose.
type ProviderFailure struct {
	Provider string
	Index    int
	Err      error
}

func (e *ProviderFailure) Error() string {
	return fmt.Sprintf("agentcontext: provider %s (index %d): %v", e.Provider, e.Index, e.Err)
}

func (e *ProviderFailure) Unwrap() error { return e.Err }

// Is classifies every required failure under ErrProviderFailed while keeping
// the more precise inner sentinel reachable through errors.Is (Go 1.20+:
// both Are and Is may be used; Is take precedence for the chain).
func (e *ProviderFailure) Is(target error) bool {
	return target == ErrProviderFailed
}
