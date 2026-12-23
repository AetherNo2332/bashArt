package api

import (
	"errors"
	"fmt"
	"testing"

	"bashart/backend/foundation/errclass"
)

// TestErrorSentinels_AreClassified pins the assets side of G8-error-hygiene:
// every sentinel is constructed through foundation/errclass, keeps errors.Is
// matching through wrapping, and carries a stable code and class. A bare
// errors.New would leave errclass.Code empty, and assets/surface/http calls
// errclass.Code, so the wire code would silently collapse to its fallback.
func TestErrorSentinels_AreClassified(t *testing.T) {
	cases := []struct {
		name  string
		err   error
		class errclass.Class
		code  string
	}{
		{"invalid input", ErrInvalidInput, errclass.ClassInvalid, "assets.invalid_input"},
		{"offload budget exceeded", ErrOffloadBudgetExceeded, errclass.ClassQuotaExceeded, "assets.offload_budget_exceeded"},
		{"quota unavailable", ErrQuotaUnavailable, errclass.ClassUnavailable, "assets.quota_unavailable"},
		{"referenced", ErrReferenced, errclass.ClassConflict, "assets.referenced"},
		{"not found", ErrNotFound, errclass.ClassNotFound, "assets.not_found"},
		{"store unavailable", ErrStoreUnavailable, errclass.ClassUnavailable, "assets.unavailable"},
		{"too many sessions", ErrTooManySessions, errclass.ClassRateLimited, "assets.too_many_sessions"},
		{"deletion pending", ErrDeletionPending, errclass.ClassConflict, "assets.deletion_pending"},
		{"storage connection failed", ErrStorageConnectionFailed, errclass.ClassUnavailable, "assets.storage_unavailable"},
		{"location unavailable", ErrLocationUnavailable, errclass.ClassUnavailable, "assets.location_unavailable"},
		{"credentials unavailable", ErrCredentialsUnavailable, errclass.ClassUnavailable, "assets.credentials_unavailable"},
		{"location in use", ErrLocationInUse, errclass.ClassConflict, "assets.location_in_use"},
		{"policy revision conflict", ErrRevisionConflict, errclass.ClassConflict, "assets.revision_conflict"},
		{"invalid assets policy", ErrInvalidPolicy, errclass.ClassInvalid, "assets.invalid_policy"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := errclass.ClassOf(tc.err); got != tc.class {
				t.Fatalf("ClassOf = %s, want %s", got, tc.class)
			}
			if got := errclass.Code(tc.err); got != tc.code {
				t.Fatalf("Code = %q, want %q", got, tc.code)
			}
			if !errors.Is(tc.err, tc.err) {
				t.Fatal("sentinel does not match itself")
			}
			if got := errclass.IsRetryable(tc.err); got != tc.class.RetryableClass() {
				t.Fatalf("IsRetryable = %v, want %v", got, tc.class.RetryableClass())
			}
			// Callers wrap sentinels with fmt.Errorf("%w: detail"); both the
			// errors.Is match and the errclass classification must survive.
			wrapped := fmt.Errorf("assets: %w: detail", tc.err)
			if !errors.Is(wrapped, tc.err) {
				t.Fatal("wrapped sentinel no longer matches errors.Is")
			}
			if !errclass.Is(wrapped, tc.class) {
				t.Fatalf("wrapped ClassOf = %s, want %s", errclass.ClassOf(wrapped), tc.class)
			}
			if got := errclass.Code(wrapped); got != tc.code {
				t.Fatalf("wrapped Code = %q, want %q", got, tc.code)
			}
			for _, other := range cases {
				if other.err != tc.err && errors.Is(tc.err, other.err) {
					t.Fatalf("sentinel %s matches %s", tc.name, other.name)
				}
			}
		})
	}
}
