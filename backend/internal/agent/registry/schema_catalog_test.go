package registry

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	agentruntime "yingce/backend/internal/agent/runtime"
)

func TestCatalogSnapshotPreservesOrderAndOwnsItsBuffers(t *testing.T) {
	first := json.RawMessage(`{"function":{"name":"canvas"}}`)
	drama := json.RawMessage(`{"function":{"name":"drama"}}`)
	native := json.RawMessage(`{"function":{"name":"read"}}`)
	calls := 0
	compiler := func(request agentruntime.CloudAgentRequest) ([]json.RawMessage, error) {
		calls++
		if request.Scope != nil && request.Scope.Type == "drama" {
			return []json.RawMessage{drama, first}, nil
		}
		if request.Budget.MaxGenerationTasks == 1 {
			return []json.RawMessage{first, json.RawMessage(`{"function":{"name":"generation"}}`)}, nil
		}
		return []json.RawMessage{first}, nil
	}
	catalog, err := NewCatalog(compiler, native)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Count() != 3 {
		t.Fatalf("artifact count: %d", catalog.Count())
	}
	want := []string{"canvas", "generation", "read", "drama"}
	if got := catalog.SupportedToolNames(); !reflect.DeepEqual(got, want) {
		t.Fatalf("supported: %v", got)
	}
	before, err := catalog.Artifact()
	if err != nil {
		t.Fatal(err)
	}
	frozenCalls := calls
	first[0], drama[0], native[0] = '!', '!', '!'
	exposed, _ := catalog.Artifact()
	exposed[0] = '!'
	names := catalog.SupportedToolNames()
	names[0] = "changed"
	after, err := catalog.Artifact()
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("catalog aliases an input or returned buffer")
	}
	if !reflect.DeepEqual(catalog.SupportedToolNames(), want) {
		t.Fatal("catalog aliases returned names")
	}
	if calls != frozenCalls {
		t.Fatal("reading the snapshot reran its compiler")
	}
}

func TestCatalogPreservesCompilerFailureIdentity(t *testing.T) {
	failure := errors.New("schema owner failed")
	compiler := func(agentruntime.CloudAgentRequest) ([]json.RawMessage, error) { return nil, failure }
	catalog, err := NewCatalog(compiler, json.RawMessage(`{"name":"read"}`))
	if catalog != nil || !errors.Is(err, failure) {
		t.Fatalf("catalog=%v err=%v", catalog, err)
	}
	var unavailable *Catalog
	if _, err := unavailable.Artifact(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil catalog: %v", err)
	}
}
