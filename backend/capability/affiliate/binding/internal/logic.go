// Package internal holds the pure binding rules: code normalization and the
// request validation shared by the binding facade. No port, no clock, no IO.
package internal

import (
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/affiliate/api"
)

// NormalizeCode trims and lowercases an affiliate code. This is the single
// normalization rule; the HTTP surface, the registration path and the store
// all receive codes already normalized by it.
func NormalizeCode(code string) string { return strings.ToLower(strings.TrimSpace(code)) }

// ValidateBind checks a bind request.
func ValidateBind(code, referredUserID string) error {
	switch {
	case strings.TrimSpace(code) == "":
		return Invalid("affiliate: code is required")
	case strings.TrimSpace(referredUserID) == "":
		return Invalid("affiliate: referred_user_id is required")
	}
	return nil
}

// ValidateBinding checks a binding lookup.
func ValidateBinding(referredUserID string) error {
	if strings.TrimSpace(referredUserID) == "" {
		return Invalid("affiliate: referred_user_id is required")
	}
	return nil
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// NotFound classifies an unknown affiliate code.
func NotFound(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrNotFound, fmt.Sprintf(format, args...))
}

// StoreError wraps a failure in the capability's own sentinel while keeping an
// already-classified error intact.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrNotFound} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}