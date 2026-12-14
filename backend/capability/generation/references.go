package generation

import (
	"encoding/json"

	"bashart/backend/capability/generation/operation"
	"bashart/backend/capability/generation/reference"
)

// ParseTaskReferences parses the role-aware task reference input.
func ParseTaskReferences(raw json.RawMessage) ([]ReferenceInput, error) {
	rule, err := reference.New(reference.Deps{})
	if err != nil {
		return nil, err
	}
	return rule.ParseTaskReferences(raw)
}

// NormalizeReferenceRole canonicalizes first/last frame role spellings.
func NormalizeReferenceRole(role string) string {
	rule, err := reference.New(reference.Deps{})
	if err != nil {
		return role
	}
	return rule.NormalizeReferenceRole(role)
}

// ReferenceGroupKey returns the task-input grouping key of one reference.
func ReferenceGroupKey(ref ReferenceInput) string {
	rule, err := reference.New(reference.Deps{})
	if err != nil {
		return ""
	}
	return rule.ReferenceGroupKey(ref)
}

// DeriveVideoOperation distinguishes first/last frames from plain reference
// images and enforces the profile's allowed operation list.
func DeriveVideoOperation(refs []ReferenceInput, allowed []string) (string, error) {
	rule, err := operation.New(operation.Deps{})
	if err != nil {
		return "", err
	}
	return rule.DeriveVideoOperation(refs, allowed)
}
