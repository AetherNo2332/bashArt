package api

import (
	"errors"
	"fmt"
	"testing"

	"bashart/backend/foundation/errclass"
)

// TestErrorSentinels_AreClassified pins the classified-sentinel contract: every
// policysettings sentinel is constructed through foundation/errclass, keeps
// errors.Is matching through wrapping, and carries the stable class, code and
// HTTP status the surface already promised. A bare errors.New would leave
// errclass.Code empty and break G8-error-hygiene's third property.
func TestErrorSentinels_AreClassified(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		class  errclass.Class
		code   string
		status int
	}{
		{"invalid key", ErrInvalidKey, errclass.ClassInvalid, "policysettings.key", 400},
		{"unknown key", ErrUnknownKey, errclass.ClassInvalid, "policysettings.unknown_key", 400},
		{"missing key", ErrMissingKey, errclass.ClassNotFound, "policysettings.missing", 404},
		{"invalid value", ErrInvalidValue, errclass.ClassInvalid, "policysettings.value", 400},
		{"invalid actor", ErrInvalidActor, errclass.ClassInvalid, "policysettings.actor", 400},
		{"store unavailable", ErrStoreUnavailable, errclass.ClassUnavailable, "policysettings.unavailable", 503},
		{"revision conflict", ErrRevisionConflict, errclass.ClassConflict, "policysettings.conflict", 409},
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
			wrapped := fmt.Errorf("policysettings: %w: detail", tc.err)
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
