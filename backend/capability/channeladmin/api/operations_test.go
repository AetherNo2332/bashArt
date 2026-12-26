package api

import "testing"

// TestOperationConstantsNonEmptyAndDistinct pins the closed vocabulary: every
// constant is non-empty and the persisted values are pairwise distinct.
func TestOperationConstantsNonEmptyAndDistinct(t *testing.T) {
	values := operationValues()
	if len(values) == 0 {
		t.Fatal("operation vocabulary is empty")
	}
	seen := make(map[string]int, len(values))
	for i, v := range values {
		if v == "" {
			t.Fatalf("operation constant at position %d is empty", i)
		}
		if dup, ok := seen[string(v)]; ok {
			t.Fatalf("operation value %q duplicated at positions %d and %d", v, dup, i)
		}
		seen[string(v)] = i
	}
}

// TestOperationValuesMatchConstantsOneToOne pins that the derived list carries
// no hand-written second list: every list entry equals one declared constant
// and every declared constant is present exactly once.
func TestOperationValuesMatchConstantsOneToOne(t *testing.T) {
	want := map[CallLogOperation]struct{}{
		OperationCreate: {},
		OperationPoll:   {},
		OperationAgent:  {},
		OperationText:   {},
	}
	got := operationValues()
	if len(got) != len(want) {
		t.Fatalf("operationValues() has %d entries, want %d", len(got), len(want))
	}
	for _, v := range got {
		if _, ok := want[v]; !ok {
			t.Fatalf("operationValues() carries undeclared value %q", v)
		}
		delete(want, v)
	}
	for v := range want {
		t.Fatalf("declared operation %q is missing from operationValues()", v)
	}
}

// TestKnownOperationsAreRecognized passes every declared constant through the
// closed-set check.
func TestKnownOperationsAreRecognized(t *testing.T) {
	for _, op := range operationValues() {
		if !isKnownOperation(string(op)) {
			t.Errorf("isKnownOperation(%q) = false, want true", op)
		}
	}
}

// TestUnknownOperationsAreRejected rejects empty, unknown and deferred values.
// The probe literals below are inputs to the check, not a vocabulary master
// list; the declared set lives only in operations.go.
func TestUnknownOperationsAreRejected(t *testing.T) {
	unknown := []string{"", "download", "upload", "query-task", "text_to_image", "CREATE", "agent-step"}
	for _, v := range unknown {
		if isKnownOperation(v) {
			t.Errorf("isKnownOperation(%q) = true, want false", v)
		}
	}
}

// TestDeferredDownloadUploadAreAbsent pins ruling B1: download/upload events
// are not persisted this batch, so they must not appear in the vocabulary.
func TestDeferredDownloadUploadAreAbsent(t *testing.T) {
	for _, v := range operationValues() {
		if v == "download" || v == "upload" {
			t.Fatalf("deferred download/upload operation %q must not be in the vocabulary", v)
		}
	}
}
