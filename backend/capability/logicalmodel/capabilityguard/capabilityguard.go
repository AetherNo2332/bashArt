// axis: logicalmodel.capabilityguard | root: T

// Package capabilityguard enforces the pure capability-coverage invariant:
// a revision's product promise must be covered by the channel's physical
// capability facts (promised subset of actual). Both sides are generation
// capability specs. The package performs no IO and holds no state.
//
// Coverage semantics follow the design ruling
// docs/design/gen2/capability-fact-vs-product-promise-2026-12-21.md §5 and the
// old project's logicalmodel/coverage.go: an empty or unrecognisable spec is
// "no constraint" (wildcard), so both an empty promise and empty channel facts
// are allowed. Only a declared, recognised constraint can reject a pair.
package capabilityguard

import (
	"encoding/json"
	"reflect"

	generationapi "bashart/backend/capability/generation/api"
)

// Deps is intentionally empty: the guard has no IO, no collaborators and no
// configuration. It exists solely to satisfy the capability facade contract
// (one closed dependency statement) without coupling callers to anything.
type Deps struct{}

// T is a stateless handle; the facade operation remains the pure Covers func.
type T struct{}

// New returns the stateless guard handle. Covers itself is a package-level
// pure function and is the operation callers inject as
// func(actual, promised string) bool.
func New(deps Deps) (T, error) {
	return T{}, nil
}

// Covers reports whether the promised capability spec is covered by the actual
// channel capability spec. Both inputs are JSON strings shaped as
// generationapi.CapabilitySpec.
//
// Empty / "{}" / malformed inputs mean "no constraint" and are allowed:
//   - an empty promise imposes nothing, so it is always covered;
//   - empty channel facts are a wildcard (unconstrained), not "no ability".
//
// Only recognised, declared constraints are compared (capability, operations,
// inputs, options, resolutions); see coversSpec.
func Covers(actualJSON, promisedJSON string) bool {
	var promised generationapi.CapabilitySpec
	if promisedJSON == "" {
		return true
	}
	if err := json.Unmarshal([]byte(promisedJSON), &promised); err != nil {
		return true // fail-open: an unrecognisable promise is not a constraint
	}
	if isEmptySpec(promised) {
		return true
	}

	var actual generationapi.CapabilitySpec
	if actualJSON == "" {
		return true
	}
	if err := json.Unmarshal([]byte(actualJSON), &actual); err != nil {
		return true // fail-open: unrecognisable channel facts are a wildcard
	}
	if isEmptySpec(actual) {
		return true
	}
	return coversSpec(actual, promised)
}

// CoversSpec is the typed counterpart of Covers for callers that already own
// the DTOs. Exported only from this facade.
func CoversSpec(actual, promised generationapi.CapabilitySpec) bool {
	if isEmptySpec(promised) || isEmptySpec(actual) {
		return true
	}
	return coversSpec(actual, promised)
}

func coversSpec(actual, promised generationapi.CapabilitySpec) bool {
	if promised.Capability != "" && actual.Capability != "" && promised.Capability != actual.Capability {
		return false
	}
	if !operationsCovered(actual, promised) {
		return false
	}
	if !inputsCovered(actual, promised) {
		return false
	}
	if !optionsCovered(actual, promised) {
		return false
	}
	return resolutionsCovered(actual, promised)
}

// operationsCovered: every promised operation must be supported by the
// channel. Empty actual operations are a wildcard (all supported).
func operationsCovered(actual, promised generationapi.CapabilitySpec) bool {
	if len(actual.Operations) == 0 {
		return true
	}
	for _, operation := range promised.Operations {
		if !containsString(actual.Operations, operation) {
			return false
		}
	}
	return true
}

// inputsCovered: each promised [min,max] must fit inside the channel's
// same-name constraint. A missing channel constraint is InputConstraint{} =
// {0,0} (old-project semantics), so only a promised {0,0} is covered.
func inputsCovered(actual, promised generationapi.CapabilitySpec) bool {
	for name, promisedConstraint := range promised.Inputs {
		if promisedConstraint.Min > promisedConstraint.Max {
			continue // empty interval imposes nothing
		}
		actualConstraint, exists := actual.Inputs[name]
		if !exists {
			actualConstraint = generationapi.InputConstraint{}
		}
		if promisedConstraint.Min < actualConstraint.Min || promisedConstraint.Max > actualConstraint.Max {
			return false
		}
	}
	return true
}

// optionsCovered: each promised option must be covered by the channel's
// same-name option. A missing channel option cannot cover a non-empty promise.
func optionsCovered(actual, promised generationapi.CapabilitySpec) bool {
	for name, promisedConstraint := range promised.Options {
		actualConstraint, exists := actual.Options[name]
		if !exists {
			return false
		}
		if !optionConstraintCovered(actualConstraint, promisedConstraint) {
			return false
		}
	}
	return true
}

func optionConstraintCovered(actual, promised generationapi.OptionConstraint) bool {
	if isWildcardOption(actual) {
		return true
	}
	if len(promised.Values) > 0 {
		for _, value := range promised.Values {
			if !optionValueSupported(actual, value) {
				return false
			}
		}
		return true
	}
	if promised.Min == nil || promised.Max == nil {
		return true // no declared range imposes nothing
	}
	if actual.Min == nil || actual.Max == nil {
		return false
	}
	return *actual.Min <= *promised.Min && *promised.Max <= *actual.Max
}

func optionValueSupported(actual generationapi.OptionConstraint, value any) bool {
	if isWildcardOption(actual) {
		return true
	}
	for _, allowed := range actual.Values {
		if sameScalar(allowed, value) {
			return true
		}
	}
	if number, ok := asFloat(value); ok && actual.Min != nil && actual.Max != nil {
		return *actual.Min <= number && number <= *actual.Max
	}
	return false
}

func isWildcardOption(constraint generationapi.OptionConstraint) bool {
	for _, value := range constraint.Values {
		if text, ok := value.(string); ok && text == "*" {
			return true
		}
	}
	return false
}

// resolutionsCovered: only preset existence/equality by name/width/height;
// generation's matchResolution tolerance is deliberately not reproduced.
func resolutionsCovered(actual, promised generationapi.CapabilitySpec) bool {
	for _, promisedPreset := range promised.Resolutions {
		found := false
		for _, actualPreset := range actual.Resolutions {
			if actualPreset.Name == promisedPreset.Name &&
				actualPreset.Width == promisedPreset.Width &&
				actualPreset.Height == promisedPreset.Height {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func isEmptySpec(spec generationapi.CapabilitySpec) bool {
	return spec.Capability == "" && len(spec.Operations) == 0 && len(spec.Inputs) == 0 &&
		len(spec.Options) == 0 && len(spec.Resolutions) == 0
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func sameScalar(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	left, leftOK := asFloat(a)
	right, rightOK := asFloat(b)
	return leftOK && rightOK && left == right
}

func asFloat(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	default:
		return 0, false
	}
}
