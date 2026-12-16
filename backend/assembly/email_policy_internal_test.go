package assembly

import (
	"context"
	"testing"
)

// TestIdentityMail_EmailAllowedRefusesNilPolicy pins the fail-closed default:
// a missing policy wiring must refuse every address instead of silently
// bypassing the domain whitelist. BuildSlice1 always wires the policy; this
// guards a future composition mistake or refactor.
func TestIdentityMail_EmailAllowedRefusesNilPolicy(t *testing.T) {
	mail := &identityMail{}
	allowed, err := mail.EmailAllowed(context.Background(), "user@example.com")
	if err == nil {
		t.Fatal("EmailAllowed with a nil policy returned no error (fail-open)")
	}
	if allowed {
		t.Fatal("EmailAllowed with a nil policy allowed the address")
	}
}
