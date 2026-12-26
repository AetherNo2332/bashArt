package assembly

import (
	"testing"
	"time"

	"bashart/backend/foundation/outbound"
)

func TestSelectProviderOutboundPrefersDedicatedClient(t *testing.T) {
	identity, err := outbound.New(outbound.Deps{Policy: outbound.Policy{Timeout: 15 * time.Second, MaxBodyBytes: 8 << 20}})
	if err != nil {
		t.Fatalf("identity outbound: %v", err)
	}
	provider, err := NewProviderOutbound(false, false)
	if err != nil {
		t.Fatalf("provider outbound: %v", err)
	}
	deps := WorkbenchDeps{
		ProviderOutbound: provider,
		Slice1:           Slice1Deps{Identity: IdentityDeps{Outbound: identity}},
	}
	if got := selectProviderOutbound(deps); got != provider {
		t.Fatal("BuildWorkbench must prefer ProviderOutbound over identity's client")
	}
	deps.ProviderOutbound = nil
	if got := selectProviderOutbound(deps); got != identity {
		t.Fatal("tests and legacy callers without ProviderOutbound must keep the identity-client fallback")
	}
}
