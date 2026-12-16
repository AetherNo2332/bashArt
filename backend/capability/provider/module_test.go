package provider

import (
	"testing"

	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider/api/contracttest"
)

func TestProviderContractThroughModule(t *testing.T) {
	contracttest.Run(t, New)
}

func TestProviderAdaptersAreExplicitAndCoverAllAxes(t *testing.T) {
	module, err := New(contracttest.DepsWithFetch(&contracttest.MemoryFetch{Body: []byte(`{}`)}))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[protocolapi.Capability]bool{}
	optionCapable := false
	for _, adapter := range module.Adapters() {
		meta := adapter.Metadata()
		if meta.ID == "" || meta.Version == "" || !meta.Enabled {
			t.Fatalf("invalid adapter metadata: %+v", meta)
		}
		for _, capability := range meta.Categories {
			seen[capability] = true
		}
		if facet, ok := adapter.(protocolapi.OptionCapability); ok && len(facet.Options()) > 0 {
			optionCapable = true
		}
	}
	for _, capability := range []protocolapi.Capability{"text", "image", "video", "audio"} {
		if !seen[capability] {
			t.Fatalf("no explicit adapter for %s", capability)
		}
	}
	if len(module.Adapters()) != 3+5+4+3 {
		t.Fatalf("adapter count = %d, want 15 explicit built-ins", len(module.Adapters()))
	}
	if !optionCapable {
		t.Fatal("no provider adapter exposed the optional OptionCapability facet")
	}
}
