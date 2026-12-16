package agentprotocol

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type exampleCase struct {
	Name  string            `json:"name"`
	Valid bool              `json:"valid"`
	Code  string            `json:"code"`
	Frame json.RawMessage   `json:"frame"`
	Extra map[string]string `json:"-"`
}

func loadCases(t *testing.T) []exampleCase {
	t.Helper()
	path := filepath.Join("..", "..", "..", "contracts", "agentprotocol", "examples", "cases.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read shared cases %s: %v", path, err)
	}
	var doc struct {
		Protocol string        `json:"protocol"`
		Cases    []exampleCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse shared cases: %v", err)
	}
	if doc.Protocol != Protocol {
		t.Fatalf("shared cases protocol = %q, want %q", doc.Protocol, Protocol)
	}
	if len(doc.Cases) < 20 {
		t.Fatalf("shared cases unexpectedly small: %d", len(doc.Cases))
	}
	return doc.Cases
}

// TestSharedCasesValidate is the Go half of the cross-language conformance
// check: the Node worker runs the very same cases.json through protocol.ts.
func TestSharedCasesValidate(t *testing.T) {
	seen := map[string]bool{}
	for _, tc := range loadCases(t) {
		if seen[tc.Name] {
			t.Fatalf("duplicate shared case name %q", tc.Name)
		}
		seen[tc.Name] = true
		err := Validate(tc.Frame)
		if tc.Valid {
			if err != nil {
				t.Errorf("%s: expected valid, got %v", tc.Name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: expected invalid with code %q, got nil", tc.Name, tc.Code)
			continue
		}
		if got := ErrorCode(err); got != tc.Code {
			t.Errorf("%s: error code = %q, want %q (%v)", tc.Name, got, tc.Code, err)
		}
	}
	for _, required := range []string{
		"claim_request_unknown_field", "renew_request_unsupported_version",
		"renew_request_fence_zero", "error_stream_interrupted_retryable_valid",
		"error_duplicate_step_mismatch_stop_valid", "error_lease_lost_stop_valid",
		"snapshot_recovery_valid", "snapshot_recovery_empty_valid",
		"snapshot_recovery_duplicate_entry", "snapshot_recovery_broken_parent_link",
		"snapshot_recovery_unknown_leaf", "snapshot_recovery_tool_result_mismatch",
		"snapshot_recovery_duplicate_call", "snapshot_recovery_stale_checkpoint_off_branch",
		"snapshot_recovery_stale_checkpoint_ahead_of_confirmed_seq",
		"snapshot_recovery_duplicate_injected_message",
	} {
		if !seen[required] {
			t.Errorf("shared cases missing required negative/positive case %q", required)
		}
	}
}

func TestErrorTaxonomy(t *testing.T) {
	for _, code := range []string{CodeUnavailable, CodeRateLimited, CodeTimeout, CodeStreamInterrupted} {
		if got := ClassOf(code); got != ClassRetryable {
			t.Errorf("ClassOf(%q) = %q, want retryable", code, got)
		}
		if !Retryable(code) {
			t.Errorf("Retryable(%q) = false, want true", code)
		}
	}
	for _, code := range []string{CodeLeaseLost, CodeCanceled, CodeDuplicateStepMismatch, CodeForbidden, CodeBudgetExhausted, CodeDefinitionMismatch} {
		if got := ClassOf(code); got != ClassStop {
			t.Errorf("ClassOf(%q) = %q, want stop", code, got)
		}
		if Retryable(code) {
			t.Errorf("Retryable(%q) = true, want false", code)
		}
	}
	if ClassOf("definitely_not_a_code") != "" {
		t.Error("unknown code must not have a class")
	}
}

func TestValidateRejectsMalformedBytes(t *testing.T) {
	for _, raw := range [][]byte{
		[]byte(""),
		[]byte("not json"),
		[]byte("[]"),
		[]byte(`{"type":"claim.request","protocol":"agentprotocol/v1","worker_id":"w","slots_free":1} trailing`),
		[]byte(`{"type":"claim.request","protocol":"agentprotocol/v1","worker_id":"w","slots_free":1.5}`),
		[]byte(`{"type":"claim.request","protocol":"agentprotocol/v1","worker_id":"w","slots_free":-1}`),
	} {
		if err := Validate(raw); err == nil {
			t.Errorf("expected malformed frame to fail: %s", raw)
		}
	}
}

func TestValidateBounded(t *testing.T) {
	if err := Validate(make([]byte, MaxFrameBytes+1)); err == nil {
		t.Fatal("oversized frame must be rejected")
	}
}
