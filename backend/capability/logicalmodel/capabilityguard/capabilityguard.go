// Package capabilityguard provides the pure capability-coverage invariant:
// a revision's product promise must be covered by the channel's physical
// capability facts (promised subset of actual). It performs no IO and holds
// no state. The only facade operation is Covers; New merely returns the same
// predicate as an injectable func value.
package capabilityguard

import (
	"encoding/json"

	"bashart/backend/capability/protocol/api"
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

// Covers reports whether the promised capability spec is fully covered by the
// actual channel capability spec (promised subset of actual). Both inputs are
// JSON strings shaped as api.CapabilitySpec. Fail-closed: malformed or empty
// actual facts never cover a non-empty promise; an empty promise covers all.
func Covers(actualJSON, promisedJSON string) bool {
	if promisedJSON == "" {
		return true
	}
	var promised api.CapabilitySpec
	if err := json.Unmarshal([]byte(promisedJSON), &promised); err != nil {
		return false
	}
	if isEmptySpec(promised) {
		return true
	}

	if actualJSON == "" {
		return false
	}
	var actual api.CapabilitySpec
	if err := json.Unmarshal([]byte(actualJSON), &actual); err != nil {
		return false
	}
	return coversSpec(actual, promised)
}

// CoversSpec is the typed counterpart of Covers, kept unexported-equivalent
// for callers that already own the DTOs. It is exported only from this facade.
func CoversSpec(actual, promised api.CapabilitySpec) bool {
	return coversSpec(actual, promised)
}

func coversSpec(actual, promised api.CapabilitySpec) bool {
	if !coversField(actual.Ratios, promised.Ratios) {
		return false
	}
	if !coversField(actual.Resolutions, promised.Resolutions) {
		return false
	}
	if !coversField(actual.Durations, promised.Durations) {
		return false
	}
	if !coversField(actual.Voices, promised.Voices) {
		return false
	}
	if !coversField(actual.Quality, promised.Quality) {
		return false
	}
	if !coversField(actual.MaxOutputs, promised.MaxOutputs) {
		return false
	}
	if !coversMap(actual.References, promised.References) {
		return false
	}
	if !coversMap(actual.Parameters, promised.Parameters) {
		return false
	}
	return true
}

func coversMap(actual, promised map[string]*api.FieldSpec) bool {
	for key, promisedField := range promised {
		actualField, ok := actual[key]
		if !ok || !coversField(actualField, promisedField) {
			return false
		}
	}
	return true
}

func coversField(actual, promised *api.FieldSpec) bool {
	if isEmptyField(promised) {
		return true
	}
	if actual == nil {
		return false
	}

	if len(promised.Values) > 0 {
		if len(actual.Values) == 0 {
			return false
		}
		allowed := make(map[string]struct{}, len(actual.Values))
		for _, value := range actual.Values {
			allowed[value] = struct{}{}
		}
		for _, value := range promised.Values {
			if _, ok := allowed[value]; !ok {
				return false
			}
		}
	}

	if promised.Min != nil && (actual.Min == nil || *promised.Min < *actual.Min) {
		return false
	}
	if promised.Max != nil && (actual.Max == nil || *promised.Max > *actual.Max) {
		return false
	}

	if promised.Control != "" && actual.Control != "" && promised.Control != actual.Control {
		return false
	}
	if promised.Kind != "" && actual.Kind != "" && promised.Kind != actual.Kind {
		return false
	}
	return true
}

func isEmptySpec(spec api.CapabilitySpec) bool {
	return isEmptyField(spec.Ratios) &&
		isEmptyField(spec.Resolutions) &&
		isEmptyField(spec.Durations) &&
		isEmptyField(spec.Voices) &&
		isEmptyField(spec.Quality) &&
		isEmptyField(spec.MaxOutputs) &&
		len(spec.References) == 0 &&
		len(spec.Parameters) == 0
}

func isEmptyField(field *api.FieldSpec) bool {
	if field == nil {
		return true
	}
	return field.Control == "" && field.Kind == "" && len(field.Values) == 0 &&
		field.Default == nil && field.Min == nil && field.Max == nil &&
		field.Step == nil && !field.Required
}
