// Package internal holds the pure bonus rules: reference keys, the business-day
// stamp and validation. No port, no clock, no IO.
package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/affiliate/api"
)

// Day formats the UTC business day used as the check-in record key segment.
func Day(now time.Time) string { return now.UTC().Format("2006-01-02") }

// SignupReferenceKey is the one-time signup bonus ledger reference key.
func SignupReferenceKey(userID string) string {
	return api.SignupReferencePrefix + userID
}

// CheckinReferenceKey is the per-day check-in bonus ledger reference key.
func CheckinReferenceKey(userID, day string) string {
	return api.CheckinReferencePrefix + userID + ":" + day
}

// ValidateUserID checks a bonus owner identifier.
func ValidateUserID(userID string) error {
	if strings.TrimSpace(userID) == "" {
		return Invalid("affiliate: user_id is required")
	}
	return nil
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// StoreError wraps a failure in the capability's own sentinel while keeping an
// already-classified error intact.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrNotFound, api.ErrForbidden} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
