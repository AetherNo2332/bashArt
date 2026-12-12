package capability

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestManifestSerializationIsDeterministic(t *testing.T) {
	registry := BuiltinRegistry()
	first, err := MarshalManifest(BuildManifest(registry))
	if err != nil {
		t.Fatalf("first marshal: %v", err)
	}
	second, err := MarshalManifest(BuildManifest(registry))
	if err != nil {
		t.Fatalf("second marshal: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("same registry produced different bytes:\n%s\n---\n%s", first, second)
	}
	if got, want := BuildManifest(registry).Hash, registry.Hash(); got != want {
		t.Fatalf("manifest hash %q, registry hash %q", got, want)
	}
}

func TestManifestKeepsVariantAndVisualOnlyDimensions(t *testing.T) {
	registry := BuiltinRegistry()
	manifest := BuildManifest(registry)

	entries := make(map[string]ManifestType, len(manifest.Types))
	for _, entry := range manifest.Types {
		if _, exists := entries[entry.Type]; exists {
			t.Fatalf("duplicate manifest type %q", entry.Type)
		}
		entries[entry.Type] = entry
	}

	// character 是 text + workflowKind=character 的变体：必须作为独立条目导出，
	// 但不能混进 Types()/agentTypes，否则前端会错误放开 add_node。
	character, ok := entries["character"]
	if !ok {
		t.Fatal("manifest missing character variant entry")
	}
	if character.Variant != "character" || character.BaseType != "text" {
		t.Fatalf("character variant=%q baseType=%q, want character/text", character.Variant, character.BaseType)
	}
	if character.Createable {
		t.Fatal("character variant must not be createable via add_node")
	}
	if hasManifestString(manifest.AgentTypes, "character") {
		t.Fatal("agentTypes must not flatten the character variant")
	}
	if hasManifestString(registry.Types(), "character") {
		t.Fatal("registry.Types() unexpectedly contains the character variant")
	}

	if !reflect.DeepEqual(manifest.AgentTypes, registry.AgentTypes()) {
		t.Fatalf("agentTypes %v, want registry.AgentTypes() %v", manifest.AgentTypes, registry.AgentTypes())
	}

	// VisualOnly 类型仍出现在全量表，但被 AgentList 剔除，不能成为 agent 创建类型。
	for _, name := range []string{"script", "batch-table"} {
		entry, ok := entries[name]
		if !ok {
			t.Fatalf("manifest missing visual-only type %q", name)
		}
		if !entry.VisualOnly {
			t.Fatalf("%q must be marked visualOnly", name)
		}
		if entry.Createable {
			t.Fatalf("visual-only %q must not be createable by agents", name)
		}
		if hasManifestString(manifest.AgentTypes, name) {
			t.Fatalf("agentTypes must not contain visual-only %q", name)
		}
	}
}

func TestManifestExcludesClosuresAndRuntimeState(t *testing.T) {
	raw, err := MarshalManifest(BuildManifest(BuiltinRegistry()))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	forbidden := []string{
		"CreateMetadata", "Seed", "Read", "Store", "Normalize",
		"ValidatePatch", "ApplyPatch", "ValidateConnection", "Metadata",
		"revision", "taskStatus", "storageKey", "auth", "approval",
		"changeSet", "diff",
	}
	var found []string
	walkManifestKeys(decoded, func(key string) {
		for _, bad := range forbidden {
			if key == bad {
				found = append(found, key)
			}
		}
	})
	if len(found) > 0 {
		t.Fatalf("manifest leaked non-serializable keys: %v", found)
	}
}

func TestManifestGoGenerateDirective(t *testing.T) {
	source, err := os.ReadFile("manifest.go")
	if err != nil {
		t.Fatalf("read manifest.go: %v", err)
	}
	want := "//go:generate go run ./cmd/export-canvas-capability-schema -output ../web/src/lib/canvas/canvas-capability.generated.json"
	if !strings.Contains(string(source), want) {
		t.Fatalf("manifest.go missing go:generate directive %q", want)
	}
}

func hasManifestString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func walkManifestKeys(value any, visit func(string)) {
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			visit(key)
			walkManifestKeys(child, visit)
		}
	case []any:
		for _, child := range node {
			walkManifestKeys(child, visit)
		}
	}
}
