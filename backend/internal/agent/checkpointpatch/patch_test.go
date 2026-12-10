package checkpointpatch

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestOwnedPatchRetainsCanonicalAndUnknownNumbers(t *testing.T) {
	raw := json.RawMessage(`{"canonical":{"messages":[{"id":9007199254740993}]},"approval":{"id":"a"},"future":9007199254740995}`)
	result, err := Apply(raw, []Change{{Path: []string{"approval"}, Before: json.RawMessage(`{"id":"a"}`), After: json.RawMessage(`null`)}})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range [][]byte{[]byte(`"id":9007199254740993`), []byte(`"future":9007199254740995`), []byte(`"approval":null`)} {
		if !bytes.Contains(result, expected) {
			t.Fatalf("owned patch changed unrelated values: %s", result)
		}
	}
}

func TestStalePatchFailsWithoutPublishingPartialChanges(t *testing.T) {
	raw := json.RawMessage(`{"count":1,"canonical":{"messages":["new"]}}`)
	result, err := Apply(raw, []Change{
		{Path: []string{"count"}, Before: json.RawMessage(`1`), After: json.RawMessage(`2`)},
		{Path: []string{"canonical", "messages"}, Before: json.RawMessage(`["old"]`), After: json.RawMessage(`["replacement"]`)},
	})
	if !errors.Is(err, ErrConflict) || result != nil {
		t.Fatalf("stale patch published a result: %s, %v", result, err)
	}
	if string(raw) != `{"count":1,"canonical":{"messages":["new"]}}` {
		t.Fatalf("input was modified: %s", raw)
	}
}

func TestAbsentNullEmptyAndDeleteRemainDistinct(t *testing.T) {
	result, err := Apply(json.RawMessage(`{"approval":null,"scope":["read"]}`), []Change{
		{Path: []string{"approval"}, Before: json.RawMessage(`null`)},
		{Path: []string{"scope"}, Before: json.RawMessage(`["read"]`), After: json.RawMessage(`[]`)},
		{Path: []string{"new"}, After: json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != `{"new":{},"scope":[]}` {
		t.Fatalf("patch collapsed explicit states: %s", result)
	}
}
