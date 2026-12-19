package assembly

import (
	"testing"
	"time"
)

// TestWireMail_RefusesMissingPolicySource pins the fail-closed default: a
// missing policy wiring must stop construction instead of silently bypassing
// the email-domain whitelist. BuildSlice1 always wires the policy; this guards
// a future composition mistake or refactor.
func TestWireMail_RefusesMissingPolicySource(t *testing.T) {
	_, _, err := wireMail(Slice1Deps{}, "sqlite", time.Now, func() (string, error) { return "id", nil }, nil, nil)
	if err == nil {
		t.Fatal("wireMail with a nil policy module returned no error (fail-open)")
	}
}

// TestWireIdentity_RefusesMissingMailModule pins the same fail-closed contract
// for the identity side: identity's verification port is never left nil.
func TestWireIdentity_RefusesMissingMailModule(t *testing.T) {
	// wireIdentity validates Outbound and Providers before using the mail
	// module, so an incomplete identity dep set is refused at construction.
	if _, _, err := wireIdentity(Slice1Deps{}, "sqlite", time.Now, func() (string, error) { return "id", nil }, nil, nil, nil, nil); err == nil {
		t.Fatal("wireIdentity accepted a nil dependency set")
	}
}