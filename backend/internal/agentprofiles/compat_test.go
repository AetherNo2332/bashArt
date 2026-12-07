package agentprofiles

import (
	"testing"

	"yingce/backend/internal/agent/profiles"
)

func TestCompatAliasesMatchOwningPackage(t *testing.T) {
	if SchemaVersionV1 != profiles.SchemaVersionV1 || ContextContractVersion != profiles.ContextContractVersion {
		t.Fatal("compat constants drifted from internal/agent/profiles")
	}
	var _ *profiles.Registry = (*Registry)(nil)
	var _ *profiles.DefinitionRegistry[profiles.Definition] = (*DefinitionRegistry[profiles.Definition])(nil)
}

func TestCompatLoadDefaultForwards(t *testing.T) {
	registry, err := LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault() failed: %v", err)
	}
	compiled, ok := registry.Resolve("platform", "")
	if !ok || compiled.Profile.ID != "platform.default" {
		t.Fatalf("Resolve() = %+v, %v", compiled, ok)
	}
	if _, err := profiles.LoadDefault(); err != nil {
		t.Fatalf("owning package LoadDefault() failed: %v", err)
	}
}
