package bootstrap

import (
	"encoding/json"
	"errors"
	"testing"
	"yingce/backend/internal/agent/checkpointpatch"
)

func TestCheckpointPatchDoesNotRoundtripCanonical(t *testing.T) {
	state := cloudAgentRuntime{ReadToolCalls: 1, RuntimeRunID: "run", EventSeqBase: 41, readCacheExecution: true}
	state.Canonical.Messages = []map[string]any{{"role": "user", "content": "current"}}
	state.Request.ReadOnlyProfile = true
	state.LastStepBreakdown = map[string]any{"tokens": int64(9007199254740993)}
	err := cloudAgentApplyCheckpointChanges(&state, []checkpointpatch.Change{{Path: []string{"readToolCalls"}, Before: json.RawMessage(`1`), After: json.RawMessage(`2`)}})
	if err != nil {
		t.Fatal(err)
	}
	if state.ReadToolCalls != 2 || state.Canonical.Messages[0]["content"] != "current" || state.LastStepBreakdown["tokens"] != int64(9007199254740993) {
		t.Fatalf("owned patch changed unrelated canonical state: %#v", state.LastStepBreakdown)
	}
	if state.RuntimeRunID != "run" || state.EventSeqBase != 41 || !state.readCacheExecution || !state.Request.ReadOnlyProfile {
		t.Fatal("owned patch lost process-local facts")
	}
}

func TestCheckpointPatchConflictLeavesOriginalMapsUnchanged(t *testing.T) {
	state := cloudAgentRuntime{ReadToolCalls: 1, ServerSnapshotHashes: map[string]string{"a": "original"}}
	err := cloudAgentApplyCheckpointChanges(&state, []checkpointpatch.Change{
		{Path: []string{"serverSnapshotHashes"}, Before: json.RawMessage(`{"a":"original"}`), After: json.RawMessage(`{"a":"replacement"}`)},
		{Path: []string{"readToolCalls"}, Before: json.RawMessage(`0`), After: json.RawMessage(`2`)},
	})
	if !errors.Is(err, checkpointpatch.ErrConflict) || state.ServerSnapshotHashes["a"] != "original" || state.ReadToolCalls != 1 {
		t.Fatalf("conflict changed original state: %v %#v", err, state.ServerSnapshotHashes)
	}
}
