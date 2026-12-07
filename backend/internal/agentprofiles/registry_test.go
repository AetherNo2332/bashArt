package agentprofiles

import (
	"slices"
	"strings"
	"testing"
)

func testDefinition(id string, version int, businessType string, isDefault bool) Definition {
	return Definition{
		ID: id, Version: version, BusinessType: businessType, IsDefault: isDefault,
		BusinessTools: []string{}, DefaultSkillScopes: []string{"global", businessType},
	}
}

func newTestDefinitionRegistry(t *testing.T, definitions ...Definition) *DefinitionRegistry[Definition] {
	t.Helper()
	registry, err := NewDefinitionRegistry(definitions,
		func(definition Definition) DefinitionMeta { return definition.Meta() },
		func(definition Definition) Definition { return definition.Clone() })
	if err != nil {
		t.Fatalf("NewDefinitionRegistry() failed: %v", err)
	}
	return registry
}

func TestDefinitionRegistryRejectsInvalidDefinitions(t *testing.T) {
	cases := []struct {
		name        string
		definitions []Definition
		wantErr     string
	}{
		{
			name:        "duplicate version",
			definitions: []Definition{testDefinition("canvas.main", 1, "canvas", true), testDefinition("canvas.main", 1, "canvas", true)},
			wantErr:     "duplicate or conflicting Agent definition",
		},
		{
			name:        "conflicting business type",
			definitions: []Definition{testDefinition("canvas.main", 1, "canvas", true), testDefinition("canvas.main", 2, "drama", false)},
			wantErr:     "duplicate or conflicting Agent definition",
		},
		{
			name:        "duplicate default",
			definitions: []Definition{testDefinition("canvas.main", 1, "canvas", true), testDefinition("canvas.alt", 1, "canvas", true)},
			wantErr:     "duplicate default Agent definitions",
		},
		{
			name:        "missing default",
			definitions: []Definition{testDefinition("canvas.main", 1, "canvas", false)},
			wantErr:     "missing default Agent definition",
		},
		{
			name:        "empty identity",
			definitions: []Definition{{Version: 1, BusinessType: "canvas", IsDefault: true}},
			wantErr:     "invalid Agent definition",
		},
		{
			name:        "zero version",
			definitions: []Definition{{ID: "canvas.main", Version: 0, BusinessType: "canvas", IsDefault: true}},
			wantErr:     "invalid Agent definition",
		},
		{
			name:        "missing business type",
			definitions: []Definition{{ID: "canvas.main", Version: 1, IsDefault: true}},
			wantErr:     "invalid Agent definition",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewDefinitionRegistry(tc.definitions,
				func(definition Definition) DefinitionMeta { return definition.Meta() },
				func(definition Definition) Definition { return definition.Clone() }); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("NewDefinitionRegistry() err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestDefinitionRegistryResolvesRegistrations(t *testing.T) {
	registry := newTestDefinitionRegistry(t,
		testDefinition("canvas.main", 2, "canvas", true),
		testDefinition("canvas.main", 1, "canvas", false),
		testDefinition("canvas.main", 3, "canvas", false),
		testDefinition("drama.main", 1, "drama", true),
	)

	for _, tc := range []struct {
		businessType string
		id           string
		wantVersion  int
	}{
		{"canvas", "", 3},
		{"canvas", "canvas.main", 3},
		{"drama", "", 1},
	} {
		definition, ok := registry.Resolve(tc.businessType, tc.id)
		if !ok || definition.Version != tc.wantVersion {
			t.Fatalf("Resolve(%q, %q) = %+v, %v; want version %d", tc.businessType, tc.id, definition, ok, tc.wantVersion)
		}
	}
	if _, ok := registry.Resolve("canvas", "drama.main"); ok {
		t.Fatal("resolved a foreign business definition")
	}
	if _, ok := registry.Resolve("unknown", ""); ok {
		t.Fatal("resolved an unregistered business type")
	}

	for _, tc := range []struct {
		id          string
		version     int
		wantPresent bool
	}{
		{"canvas.main", 1, true},
		{"canvas.main", 2, true},
		{"canvas.main", 3, true},
		{"canvas.main", 4, false},
		{"canvas.unknown", 1, false},
	} {
		if _, ok := registry.Frozen(tc.id, tc.version); ok != tc.wantPresent {
			t.Fatalf("Frozen(%q, %d) present = %v, want %v", tc.id, tc.version, ok, tc.wantPresent)
		}
	}

	all := registry.All()
	versions := make([]int, 0, len(all))
	for _, definition := range all {
		versions = append(versions, definition.Version)
	}
	if !slices.Equal(versions, []int{2, 1, 3, 1}) {
		t.Fatalf("All() registration order = %v, want [2 1 3 1]", versions)
	}
}

func TestDefinitionRegistryCloneIsolation(t *testing.T) {
	tools := []string{"canvas_apply_ops"}
	registry := newTestDefinitionRegistry(t, Definition{
		ID: "canvas.main", Version: 1, BusinessType: "canvas", IsDefault: true,
		BusinessTools: tools, SkillIDs: []string{"skill-a"}, DefaultSkillScopes: []string{"global"},
	})
	tools[0] = "mutated_after_add"

	definition, ok := registry.Resolve("canvas", "")
	if !ok || definition.BusinessTools[0] != "canvas_apply_ops" {
		t.Fatalf("registry stored caller slice: %+v", definition.BusinessTools)
	}
	definition.BusinessTools[0] = "mutated_result"
	definition.DefaultSkillScopes[0] = "mutated_result"
	stored, _ := registry.Frozen("canvas.main", 1)
	if !slices.Equal(stored.BusinessTools, []string{"canvas_apply_ops"}) || !slices.Equal(stored.DefaultSkillScopes, []string{"global"}) {
		t.Fatalf("resolved copy mutated registry state: %+v", stored)
	}

	meta := stored.Meta()
	if meta != (DefinitionMeta{ID: "canvas.main", Version: 1, BusinessType: "canvas", IsDefault: true}) {
		t.Fatalf("Meta() = %+v", meta)
	}
	if stored.Key() != (DefinitionKey{ID: "canvas.main", Version: 1}) {
		t.Fatalf("Key() = %+v", stored.Key())
	}
}

func TestDefinitionRegistryNilProjections(t *testing.T) {
	if _, err := NewDefinitionRegistry([]Definition{}, nil, func(definition Definition) Definition { return definition }); err == nil {
		t.Fatal("nil meta projection was accepted")
	}
	if _, err := NewDefinitionRegistry([]Definition{}, func(definition Definition) DefinitionMeta { return definition.Meta() }, nil); err == nil {
		t.Fatal("nil clone projection was accepted")
	}
}
