package checkpointpatch

import (
	"bytes"
	"encoding/json"
	"testing"

	agentruntime "yingce/backend/internal/agent/runtime"
)

type adoptState struct {
	Large  int64 `json:"large"`
	Count  int   `json:"count"`
	Nested struct {
		Value int    `json:"value"`
		Keep  string `json:"keep"`
	} `json:"nested"`
	Keep    []string       `json:"keep"`
	Payload map[string]any `json:"payload"`
}

func TestStateCheckpointRoundTripsAndAdoptsOwnedFields(t *testing.T) {
	payload := map[string]any{"revision": int64(9007199254740995)}
	state := adoptState{Large: 9007199254740993, Count: 2, Keep: []string{"keep"}, Payload: payload}
	state.Nested.Value, state.Nested.Keep = 3, "nested-keep"
	checkpoint, err := StateCheckpoint(&state)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(checkpoint.Raw, []byte(`9007199254740993`)) {
		t.Fatalf("state checkpoint lost an integer outside float64: %s", checkpoint.Raw)
	}
	var large int64
	var value int
	if err := AdoptFields(checkpoint, Target("large", &large), Target("nested.value", &value)); err != nil {
		t.Fatal(err)
	}
	if large != 9007199254740993 || value != 3 {
		t.Fatalf("adopted = %d / %d", large, value)
	}
	if state.Nested.Keep != "nested-keep" || len(state.Keep) != 1 || state.Keep[0] != "keep" {
		t.Fatal("adoption replaced unowned sibling state")
	}
	state.Payload["identity"] = true
	if payload["identity"] != true || payload["revision"] != int64(9007199254740995) {
		t.Fatal("adoption changed the unowned payload map")
	}
}

func TestAdoptFieldsFailsWithoutPartialWrite(t *testing.T) {
	checkpoint := agentruntime.Checkpoint{Raw: json.RawMessage(`{"count":8,"nested":{"value":"invalid"}}`)}
	state := adoptState{Count: 7}
	state.Nested.Value = 5
	if err := AdoptFields(checkpoint, Target("count", &state.Count), Target("nested.value", &state.Nested.Value)); err == nil {
		t.Fatal("accepted an invalid field")
	}
	if state.Count != 7 || state.Nested.Value != 5 {
		t.Fatalf("partial adoption = %+v", state)
	}
}

func TestAdoptFieldsLeavesCheckpointRawUnchanged(t *testing.T) {
	raw := json.RawMessage(`{"count":8,"private":9007199254740995}`)
	checkpoint := agentruntime.Checkpoint{Raw: bytes.Clone(raw)}
	count := 0
	if err := AdoptFields(checkpoint, Target("count", &count)); err != nil {
		t.Fatal(err)
	}
	if count != 8 || !bytes.Equal(checkpoint.Raw, raw) {
		t.Fatalf("count=%d raw=%s", count, checkpoint.Raw)
	}
}

func TestAdoptFieldsRejectsMissingParentEmptyPathAndNilTarget(t *testing.T) {
	checkpoint := agentruntime.Checkpoint{Raw: json.RawMessage(`{"count":1}`)}
	var count, nested int
	if err := AdoptFields(checkpoint, Target("nested.value", &nested)); err == nil {
		t.Fatal("accepted an absent nested parent")
	}
	if err := AdoptFields(checkpoint, Target("", &count)); err == nil {
		t.Fatal("accepted an empty path")
	}
	if err := AdoptFields(checkpoint, Target[int]("count", nil)); err == nil {
		t.Fatal("accepted a nil target")
	}
	if err := AdoptFields(agentruntime.Checkpoint{Raw: json.RawMessage(`null`)}, Target("count", &count)); err == nil {
		t.Fatal("accepted a null root")
	}
}
