// Package reasoning owns the protocol-neutral reasoning capability declaration
// of one logical-model revision capability_spec_json (`reasoning` block).
//
// The block only names the Pi canonical ThinkingLevel values the revision
// supports (plus an optional default). Provider wire values (for example
// OpenAI's reasoning_effort) belong to the text protocol adapters, which are
// the only layer that knows how a protocol expresses a level.
package reasoning

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/capability/logicalmodel/api"
)

// Off is the canonical "no reasoning" level. It is always allowed and is not
// listed in ReasoningCapability.Levels (which contains only reasoning levels).
const Off = "off"

// isCanonicalLevel reports whether level belongs to the closed Pi ThinkingLevel
// vocabulary (without "off"). A switch keeps the package free of mutable globals.
func isCanonicalLevel(level string) bool {
	switch level {
	case "minimal", "low", "medium", "high", "xhigh", "max":
		return true
	}
	return false
}

// Deps is the closed (empty) dependency statement of this pure facade.
type Deps struct{}

// T is a stateless handle over the reasoning invariant.
type T struct{}

// New validates the dependency statement and returns the pure handle.
func New(deps Deps) (T, error) { return T{}, nil }

// Parse extracts the reasoning block from a revision capability_spec_json.
// present=false means the spec does not declare reasoning at all (zero
// capability, no constraints). Malformed or invalid declared blocks fail
// closed with api.ErrInvalid.
func Parse(capabilitySpecJSON string) (api.ReasoningCapability, bool, error) {
	var spec map[string]json.RawMessage
	if err := json.Unmarshal([]byte(capabilitySpecJSON), &spec); err != nil || spec == nil {
		return api.ReasoningCapability{}, false, fmt.Errorf("%w: capability spec must be a JSON object", api.ErrInvalid)
	}
	raw, ok := spec["reasoning"]
	if !ok {
		return api.ReasoningCapability{}, false, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return api.ReasoningCapability{}, false, nil
	}
	var capability api.ReasoningCapability
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&capability); err != nil {
		return api.ReasoningCapability{}, false, fmt.Errorf("%w: reasoning: %v", api.ErrInvalid, err)
	}
	if err := validate(capability); err != nil {
		return api.ReasoningCapability{}, false, err
	}
	return capability, true, nil
}

// Validate checks the spec's reasoning block when present. A spec without a
// reasoning block is valid (reasoning is simply not declared).
func Validate(capabilitySpecJSON string) error {
	_, _, err := Parse(capabilitySpecJSON)
	return err
}

func validate(c api.ReasoningCapability) error {
	if !c.Supported {
		if len(c.Levels) > 0 {
			return fmt.Errorf("%w: reasoning.levels must be empty when reasoning is not supported", api.ErrInvalid)
		}
		if c.Default != "" && c.Default != Off {
			return fmt.Errorf("%w: reasoning.default must be empty or %q when reasoning is not supported", api.ErrInvalid, Off)
		}
		return nil
	}
	if len(c.Levels) == 0 {
		return fmt.Errorf("%w: reasoning.levels is required when reasoning is supported", api.ErrInvalid)
	}
	seen := make(map[string]bool, len(c.Levels))
	for _, level := range c.Levels {
		if !isCanonicalLevel(level) {
			return fmt.Errorf("%w: reasoning.levels[%q] is not a canonical Pi thinking level", api.ErrInvalid, level)
		}
		if seen[level] {
			return fmt.Errorf("%w: reasoning.levels contains duplicate %q", api.ErrInvalid, level)
		}
		seen[level] = true
	}
	if c.Default != "" && c.Default != Off && !seen[c.Default] {
		return fmt.Errorf("%w: reasoning.default %q is not one of the supported levels", api.ErrInvalid, c.Default)
	}
	return nil
}

// AllowedLevels returns the allowed canonical levels for the capability: "off"
// plus the declared levels when reasoning is supported.
func AllowedLevels(c api.ReasoningCapability) []string {
	out := []string{Off}
	if !c.Supported {
		return out
	}
	out = append(out, c.Levels...)
	return out
}

// Resolve returns the effective canonical level for a requested value.
// An absent request uses the declared default, else "off". An explicit value
// must be "off" or one of the declared supported levels; anything else is
// rejected with api.ErrInvalid rather than clamped (a silent change of
// reasoning cost/behaviour would make the UI and the frozen snapshot diverge).
func Resolve(c api.ReasoningCapability, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		if c.Default != "" {
			return c.Default, nil
		}
		return Off, nil
	}
	if requested == Off {
		return Off, nil
	}
	if c.Supported {
		for _, level := range c.Levels {
			if level == requested {
				return level, nil
			}
		}
	}
	return "", fmt.Errorf("%w: reasoning level %q is not supported by the selected model", api.ErrInvalid, requested)
}
