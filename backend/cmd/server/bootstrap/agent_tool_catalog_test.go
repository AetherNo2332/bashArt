package bootstrap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	agentregistry "yingce/backend/internal/agent/registry"
)

// This is the offline export path: no Host, repository or installation call.
func TestOfflineToolCatalogMatchesPublishedContract(t *testing.T) {
	catalog, err := ToolCatalog()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := catalog.Artifact()
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "agent", "harness", "TOOL_SCHEMA.json"))
	if err != nil {
		t.Fatal(err)
	}
	var actual, expected agentregistry.SchemaArtifact
	if err := json.Unmarshal(raw, &actual); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(stored, &expected); err != nil {
		t.Fatal(err)
	}
	var actualValue, expectedValue any
	if err := json.Unmarshal(raw, &actualValue); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(stored, &expectedValue); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actualValue, expectedValue) {
		t.Fatal("offline catalog differs from the published ordered schema contract")
	}
	if actual.SchemaVersion != expected.SchemaVersion {
		t.Fatal("schema version changed")
	}
	if catalog.Count() != len(expected.Tools) {
		t.Fatalf("tool count: %d", catalog.Count())
	}
	if !reflect.DeepEqual(catalog.SupportedToolNames(), CloudAgentSupportedToolNames()) {
		t.Fatal("offline supported tools differ from the host's real compiler")
	}
}
