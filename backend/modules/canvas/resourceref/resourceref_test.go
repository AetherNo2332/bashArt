package resourceref_test

import (
	"context"
	"encoding/json"
	"testing"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
	"bashart/backend/modules/canvas/node"
	"bashart/backend/modules/canvas/resourceref"
)

func outputsPath(t *testing.T) string {
	t.Helper()
	field, ok := node.FieldOf("image", node.KeyOutputs)
	if !ok {
		t.Fatal("image node has no declared outputs field")
	}
	return field.Path
}

func outputsRaw(t *testing.T, outputs ...node.Output) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(outputs)
	if err != nil {
		t.Fatalf("marshal outputs: %v", err)
	}
	return raw
}

func TestResourceReferenced_LiveOutputsOnly(t *testing.T) {
	ctx := context.Background()
	store := contracttest.NewMemoryStore()
	store.SeedCanvas("c-live", "alice", 1)
	store.PutNode("alice", "c-live", api.NodeRecord{ID: "n-live", Type: "image", Version: 1})
	store.PutField("alice", "c-live", "n-live", outputsPath(t), outputsRaw(t,
		node.Output{ID: "out-1", AssetID: "resource-1", Version: 1},
		node.Output{ID: "out-2", AssetID: "resource-2", Version: 1},
	), 1)
	// A deleted node and a deleted canvas keep their rows, but no longer make
	// the resources look referenced.
	store.PutNode("alice", "c-live", api.NodeRecord{ID: "n-deleted", Type: "image", Version: 1, Deleted: true})
	store.PutField("alice", "c-live", "n-deleted", outputsPath(t), outputsRaw(t,
		node.Output{ID: "out-del", AssetID: "resource-del-node", Version: 1},
	), 1)
	store.SeedCanvas("c-deleted", "bob", 1)
	store.PutNode("bob", "c-deleted", api.NodeRecord{ID: "n-other", Type: "video", Version: 1})
	store.PutField("bob", "c-deleted", "n-other", outputsPath(t), outputsRaw(t,
		node.Output{ID: "out-canvas", AssetID: "resource-del-canvas", Version: 1},
	), 1)
	if err := store.Delete(ctx, "bob", "c-deleted", "2026-12-21T00:00:00Z"); err != nil {
		t.Fatalf("delete canvas fixture: %v", err)
	}
	checker, err := resourceref.New(resourceref.Deps{Source: store})
	if err != nil {
		t.Fatalf("new checker: %v", err)
	}
	for _, resourceID := range []string{"resource-1", "resource-2"} {
		referenced, err := checker.ResourceReferenced(ctx, resourceID)
		if err != nil || !referenced {
			t.Fatalf("ResourceReferenced(%q) = %v, %v; want true", resourceID, referenced, err)
		}
	}
	for _, resourceID := range []string{"resource-3", "resource-del-node", "resource-del-canvas", ""} {
		referenced, err := checker.ResourceReferenced(ctx, resourceID)
		if err != nil || referenced {
			t.Fatalf("ResourceReferenced(%q) = %v, %v; want false", resourceID, referenced, err)
		}
	}
}

func TestResourceReferenced_CorruptOutputsFailClosed(t *testing.T) {
	ctx := context.Background()
	store := contracttest.NewMemoryStore()
	store.SeedCanvas("c1", "alice", 1)
	store.PutNode("alice", "c1", api.NodeRecord{ID: "n1", Type: "image", Version: 1})
	store.PutField("alice", "c1", "n1", outputsPath(t), json.RawMessage(`{"not":"an array"}`), 1)
	checker, err := resourceref.New(resourceref.Deps{Source: store})
	if err != nil {
		t.Fatalf("new checker: %v", err)
	}
	referenced, err := checker.ResourceReferenced(ctx, "resource-1")
	if err == nil || referenced {
		t.Fatalf("corrupt outputs = %v, %v; want false with error (fail-closed)", referenced, err)
	}
}

func TestNew_RequiresStore(t *testing.T) {
	if _, err := resourceref.New(resourceref.Deps{}); err == nil {
		t.Fatal("New without Source must fail closed")
	}
}
