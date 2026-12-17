package assembly

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestAgentWorkerOperationBindingDigest_UsesCanonicalJSON(t *testing.T) {
	binding := agentWorkerOperationBinding{
		OwnerUserID: "alice",
		RunID:       "run-1",
		OperationID: "op-1",
		ToolName:    "test.tool.write",
		ToolVersion: 1,
		ArgsDigest:  "args-digest",
		Scope:       agentWorkerScopeRef{Type: "asset", ID: "asset-1"},
	}
	raw, err := json.Marshal(binding)
	if err != nil {
		t.Fatalf("marshal binding: %v", err)
	}
	canonical, err := agentWorkerCanonicalJSON(raw)
	if err != nil {
		t.Fatalf("canonicalize binding: %v", err)
	}
	wantCanonical := `{"args_digest":"args-digest","operation_id":"op-1","owner_user_id":"alice","run_id":"run-1","scope":{"id":"asset-1","type":"asset"},"tool_name":"test.tool.write","tool_version":1}`
	if string(canonical) != wantCanonical {
		t.Fatalf("canonical binding = %s, want %s", canonical, wantCanonical)
	}
	wantSum := sha256.Sum256([]byte(wantCanonical))
	want := hex.EncodeToString(wantSum[:])
	got, err := agentWorkerOperationBindingDigest(binding)
	if err != nil {
		t.Fatalf("agentWorkerOperationBindingDigest: %v", err)
	}
	if got != want {
		t.Fatalf("binding digest = %s, want canonical digest %s", got, want)
	}
	rawSum := sha256.Sum256(raw)
	if hex.EncodeToString(rawSum[:]) == want {
		t.Fatal("test vector must distinguish struct field order from canonical key order")
	}
}
