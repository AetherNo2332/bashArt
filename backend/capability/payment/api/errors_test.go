package api

import (
	"errors"
	"fmt"
	"testing"

	"bashart/backend/foundation/errclass"
)

// TestErrorSentinels_AreClassified pins the classified-sentinel contract: every
// payment sentinel is constructed through foundation/errclass, keeps errors.Is
// matching through wrapping, and carries the stable class and code the surface
// already reads through errclass.Code / errclass.ClassOf. A bare errors.New
// would leave errclass.Code empty and break G8-error-hygiene's third property.
func TestErrorSentinels_AreClassified(t *testing.T) {
	cases := []struct {
		name  string
		err   error
		class errclass.Class
		code  string
	}{
		{"invalid request", ErrInvalidRequest, errclass.ClassInvalid, "payment.invalid_request"},
		{"illegal transition", ErrIllegalTransition, errclass.ClassConflict, "payment.illegal_transition"},
		{"not found", ErrNotFound, errclass.ClassNotFound, "payment.not_found"},
		{"limit exceeded", ErrLimitExceeded, errclass.ClassQuotaExceeded, "payment.limit_exceeded"},
		{"signature invalid", ErrSignatureInvalid, errclass.ClassInvalid, "payment.signature_invalid"},
		{"gateway unavailable", ErrGatewayUnavailable, errclass.ClassUnavailable, "payment.provider_unavailable"},
		{"store unavailable", ErrStoreUnavailable, errclass.ClassUnavailable, "payment.unavailable"},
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
			// Callers wrap sentinels with fmt.Errorf("%w: detail"); both the
			// errors.Is match and the errclass classification must survive.
			wrapped := fmt.Errorf("payment: %w: detail", tc.err)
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
