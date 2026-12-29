// axis: logicalmodel.window | root: T
//
// Package window owns the protocol-neutral context/output token window
// declaration of one logical-model revision capability_spec_json (the root
// keys context_window and max_output_tokens).
//
// The declaration is optional: a missing or null key means "not declared".
// A declared value must be a positive integer; every other shape (wrong type,
// zero, negative, fraction, exponent, overflow) fails closed with
// api.ErrInvalid. Other capability-spec fields are never inspected or
// rejected here.
package window

import (
	"bytes"
	"encoding/json"
	"fmt"

	"bashart/backend/capability/logicalmodel/api"
)

// Deps is the closed (empty) dependency statement of this pure facade.
type Deps struct{}

// T is a stateless handle over the token-window invariant.
type T struct{}

// New validates the dependency statement and returns the pure handle.
func New(deps Deps) (T, error) { return T{}, nil }

// Parse extracts the optional token-window declaration from a revision
// capability_spec_json. present=false means neither field is declared (or both
// are null). Any malformed spec or invalid declared field fails closed with
// api.ErrInvalid.
func Parse(capabilitySpecJSON string) (api.ModelWindow, bool, error) {
	var spec map[string]json.RawMessage
	if err := json.Unmarshal([]byte(capabilitySpecJSON), &spec); err != nil || spec == nil {
		return api.ModelWindow{}, false, fmt.Errorf("%w: capability spec must be a JSON object", api.ErrInvalid)
	}
	contextWindow, contextDeclared, err := parsePositiveInt(spec, "context_window")
	if err != nil {
		return api.ModelWindow{}, false, err
	}
	maxOutputTokens, maxOutputDeclared, err := parsePositiveInt(spec, "max_output_tokens")
	if err != nil {
		return api.ModelWindow{}, false, err
	}
	if !contextDeclared && !maxOutputDeclared {
		return api.ModelWindow{}, false, nil
	}
	return api.ModelWindow{ContextWindow: contextWindow, MaxOutputTokens: maxOutputTokens}, true, nil
}

// Validate checks the spec's token-window fields when present. A spec without
// either field is valid (the window is simply not declared).
func Validate(capabilitySpecJSON string) error {
	_, _, err := Parse(capabilitySpecJSON)
	return err
}

// parsePositiveInt decodes one optional root field strictly. Absent or null
// returns declared=false; any non-integer JSON token, non-positive number or
// value outside Go's int range fails closed with api.ErrInvalid.
func parsePositiveInt(spec map[string]json.RawMessage, name string) (int, bool, error) {
	raw, ok := spec[name]
	if !ok {
		return 0, false, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, false, nil
	}
	var value int
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return 0, false, fmt.Errorf("%w: %s must be a positive integer", api.ErrInvalid, name)
	}
	if value <= 0 {
		return 0, false, fmt.Errorf("%w: %s must be a positive integer", api.ErrInvalid, name)
	}
	return value, true, nil
}
