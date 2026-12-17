// Package projection is the pure read projection of the agent receipt journal:
// it turns the journal's stored vocabulary (intent/succeeded/failed) into the
// panel-facing state without writing a ledger or calling a business domain.
package projection

import "errors"

// ErrInvalid is the classified invalid-input failure.
var ErrInvalid = errors.New("agentreceipt/projection: invalid receipt")

// Receipt is the journal row shape this pure projection reads.
type Receipt struct {
	OperationKey string
	CallID       string
	ToolName     string
	Status       string
	ResultJSON   string
}

// View is the projected receipt state. State is one of pending, applied,
// failed or unknown; HasResult is true only for an applied receipt.
type View struct {
	OperationKey string
	CallID       string
	ToolName     string
	State        string
	HasResult    bool
}

// Deps is an explicit empty dependency statement: the projection is pure.
type Deps struct{}

// T is the immutable projection.
type T struct{}

// New returns the pure receipt projection.
func New(deps Deps) (*T, error) {
	_ = deps
	return &T{}, nil
}

// Project maps one journal receipt to its view. A missing identity field is an
// error; an unrecognised status is surfaced as "unknown" (never guessed as
// applied or retried).
func (t *T) Project(r Receipt) (View, error) {
	if t == nil || r.OperationKey == "" || r.CallID == "" || r.ToolName == "" {
		return View{}, ErrInvalid
	}
	v := View{OperationKey: r.OperationKey, CallID: r.CallID, ToolName: r.ToolName}
	switch r.Status {
	case "succeeded":
		v.State = "applied"
		v.HasResult = true
	case "failed":
		v.State = "failed"
	case "intent":
		v.State = "pending"
	default:
		v.State = "unknown"
	}
	return v, nil
}
