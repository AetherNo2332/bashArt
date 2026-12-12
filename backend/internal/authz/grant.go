package authz

import (
	"strings"
	"time"

	"yingce/backend/internal/identity"
)

// ValidateGrant verifies structural completeness and expiry. It does not bind
// the grant to a principal, target, or epoch; callers with a lease must also
// use ValidateGrantEpoch and the registry binding checks.
func ValidateGrant(grant identity.Grant, now time.Time) error {
	if strings.TrimSpace(grant.ID) == "" ||
		strings.TrimSpace(grant.Subject) == "" ||
		!grant.Owner.Valid() ||
		!grant.Target.Valid() ||
		grant.Epoch <= 0 ||
		!grant.Capabilities.Valid() {
		return ErrInvalidGrant
	}
	if !now.Before(grant.ExpiresAt) {
		return ErrGrantExpired
	}
	return nil
}

// ValidateGrantEpoch rejects a grant whose epoch does not match the expected
// lease or runtime epoch. Missing or non-positive epochs fail closed.
func ValidateGrantEpoch(grant identity.Grant, expectedEpoch int64) error {
	if expectedEpoch <= 0 {
		return ErrInvalidGrantEpoch
	}
	if grant.Epoch <= 0 {
		return ErrInvalidGrant
	}
	if grant.Epoch != expectedEpoch {
		return ErrGrantEpochMismatch
	}
	return nil
}
