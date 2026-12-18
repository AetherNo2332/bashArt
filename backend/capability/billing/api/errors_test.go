package api

import (
	"errors"
	"fmt"
	"testing"

	"bashart/backend/foundation/errclass"
)

// TestErrorSentinels_AreClassified pins the S6 contract: every billing sentinel
// is constructed through foundation/errclass, keeps errors.Is matching through
// wrapping, and carries a stable code and HTTP class. A bare errors.New would
// leave errclass.Code empty and make surface/http emit an empty wire code.
func TestErrorSentinels_AreClassified(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		class  errclass.Class
		code   string
		status int
	}{
		{"invalid request", ErrInvalidRequest, errclass.ClassInvalid, "billing.invalid_request", 400},
		{"insufficient credits", ErrInsufficientCredits, errclass.ClassQuotaExceeded, "billing.insufficient_credits", 402},
		{"refund exceeds", ErrRefundExceeds, errclass.ClassConflict, "billing.refund_exceeds", 409},
		{"illegal transition", ErrIllegalTransition, errclass.ClassConflict, "billing.illegal_transition", 409},
		{"not found", ErrNotFound, errclass.ClassNotFound, "billing.not_found", 404},
		{"limit exceeded", ErrLimitExceeded, errclass.ClassRateLimited, "billing.limit_exceeded", 429},
		{"signature invalid", ErrSignatureInvalid, errclass.ClassInvalid, "billing.signature_invalid", 400},
		{"store unavailable", ErrStoreUnavailable, errclass.ClassUnavailable, "billing.unavailable", 503},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := errclass.ClassOf(tc.err); got != tc.class {
				t.Fatalf("ClassOf = %s, want %s", got, tc.class)
			}
			if got := errclass.Code(tc.err); got != tc.code {
				t.Fatalf("Code = %q, want %q", got, tc.code)
			}
			if got := errclass.ClassOf(tc.err).HTTPStatus(); got != tc.status {
				t.Fatalf("HTTPStatus = %d, want %d", got, tc.status)
			}
			if !errors.Is(tc.err, tc.err) {
				t.Fatal("sentinel does not match itself")
			}
			// Callers wrap sentinels with fmt.Errorf("%w: detail"); both the
			// errors.Is match and the errclass classification must survive.
			wrapped := fmt.Errorf("billing: %w: detail", tc.err)
			if !errors.Is(wrapped, tc.err) {
				t.Fatal("wrapped sentinel no longer matches errors.Is")
			}
			if !errclass.Is(wrapped, tc.class) {
				t.Fatalf("wrapped ClassOf = %s, want %s", errclass.ClassOf(wrapped), tc.class)
			}
			if got := errclass.Code(wrapped); got != tc.code {
				t.Fatalf("wrapped Code = %q, want %q", got, tc.code)
			}
			if got := errclass.IsRetryable(wrapped); got != tc.class.RetryableClass() {
				t.Fatalf("wrapped IsRetryable = %v, want %v", got, tc.class.RetryableClass())
			}
			// A sentinel must not match a sibling: the classification would
			// otherwise be indistinguishable on the wire.
			for _, other := range cases {
				if other.err != tc.err && errors.Is(tc.err, other.err) {
					t.Fatalf("sentinel %s matches %s", tc.name, other.name)
				}
			}
		})
	}
}
