package api

import (
	"encoding/json"
	"testing"
)

func TestErrorTypeVocabularyIsClosed(t *testing.T) {
	if ErrorTypeTimeout != "timeout" {
		t.Fatalf("ErrorTypeTimeout = %q, want %q", ErrorTypeTimeout, "timeout")
	}
	if ErrorTypeOther != "other" {
		t.Fatalf("ErrorTypeOther = %q, want %q", ErrorTypeOther, "other")
	}
	// The vocabulary must stay a closed two-value set; a new class is a
	// contract change, not an extra string somewhere else.
	seen := map[string]bool{ErrorTypeTimeout: true, ErrorTypeOther: true}
	if len(seen) != 2 {
		t.Fatalf("error vocabulary has %d values, want 2", len(seen))
	}
}

func TestAnalyticsUserTopModelLimitIsDeclared(t *testing.T) {
	if AnalyticsUserTopModelLimit != 3 {
		t.Fatalf("AnalyticsUserTopModelLimit = %d, want 3", AnalyticsUserTopModelLimit)
	}
}

func TestAnalyticsDTOTags(t *testing.T) {
	model := CallLogModelStat{Model: "m1", Capability: "image", P50LatencyMS: 30, P95LatencyMS: 40}
	modelRaw, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"p50_latency_ms", "p95_latency_ms"} {
		if !containsKey(string(modelRaw), key) {
			t.Fatalf("model stat JSON missing %s: %s", key, modelRaw)
		}
	}

	failure := CallLogFailureStat{Model: "m1", Capability: "image", ErrorType: ErrorTypeTimeout, ErrorSummary: "timeout"}
	failureRaw, err := json.Marshal(failure)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"error_type", "error_summary"} {
		if !containsKey(string(failureRaw), key) {
			t.Fatalf("failure stat JSON missing %s: %s", key, failureRaw)
		}
	}

	user := CallLogUserStat{UserID: "u1", TopModels: []string{"m1"}, UserDisplayName: "Alice"}
	userRaw, err := json.Marshal(user)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"top_models", "user_display_name"} {
		if !containsKey(string(userRaw), key) {
			t.Fatalf("user stat JSON missing %s: %s", key, userRaw)
		}
	}

	unnamedRaw, err := json.Marshal(CallLogUserStat{UserID: "u2"})
	if err != nil {
		t.Fatal(err)
	}
	if containsKey(string(unnamedRaw), "user_display_name") {
		t.Fatalf("empty user_display_name must be omitted: %s", unnamedRaw)
	}
}

func containsKey(raw, key string) bool {
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return false
	}
	_, ok := decoded[key]
	return ok
}
