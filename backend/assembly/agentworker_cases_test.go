package assembly

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestAgentWorkerContractCasesFile pins the cross-language R02b contract
// fixture: both B04/B05/B06 Go ports and B07/B08 Node code implement this same
// version/error/delegation/approval/lease vocabulary.
func TestAgentWorkerContractCasesFile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "contracts", "agentworker", "v1", "cases.json"))
	if err != nil {
		t.Fatalf("read shared cases: %v", err)
	}
	var doc struct {
		SchemaVersion   string `json:"schema_version"`
		ContractVersion string `json:"contract_version"`
		Errors          []struct {
			HTTP      int    `json:"http"`
			Code      string `json:"code"`
			Retryable bool   `json:"retryable"`
		} `json:"errors"`
		Cases []struct {
			Name   string          `json:"name"`
			Expect json.RawMessage `json:"expect"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse shared cases: %v", err)
	}
	if doc.SchemaVersion != "bashart-agentworker-cases/v1" || doc.ContractVersion != agentWorkerContractVersion {
		t.Fatalf("shared cases version = %q/%q, want contract %q", doc.SchemaVersion, doc.ContractVersion, agentWorkerContractVersion)
	}
	codes := map[string]bool{}
	for _, item := range doc.Errors {
		if item.Code == "" || item.HTTP < 400 {
			t.Fatalf("invalid error case: %+v", item)
		}
		codes[item.Code] = true
	}
	for _, want := range []string{"contract_version_unsupported", "unauthorized", "forbidden", "owner_inactive", "approval_required", "approval_invalid", "lease_lost", "idempotency_conflict", "unavailable"} {
		if !codes[want] {
			t.Fatalf("shared cases missing error code %q", want)
		}
	}
	if len(doc.Cases) < 8 {
		t.Fatalf("shared cases count = %d, want the frozen positive/negative matrix", len(doc.Cases))
	}
}
