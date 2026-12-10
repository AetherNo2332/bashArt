package bootstrap

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"yingce/backend/internal/agent/pi"
	agentruntime "yingce/backend/internal/agent/runtime"
)

func TestPiCheckpointAdoptionPreservesUnownedValues(t *testing.T) {
	const large int64 = 9007199254740993
	payload := map[string]any{"revision": large, "nested": map[string]any{"revision": large}}
	message := map[string]any{"role": "user", "revision": large, "content": payload}
	cache := json.RawMessage(`{"revision":9007199254740993}`)
	native := &pi.NativeCompaction{Preparation: json.RawMessage(`{"frozen":true}`)}
	state := cloudAgentRuntime{
		Events:            []cloudAgentEvent{{Payload: payload}},
		Canonical:         canonicalAgentRequest{Messages: []map[string]any{message}, ToolChoice: "required", PassReasoning: true},
		ToolReadResults:   map[string]cloudAgentCachedToolResult{"read": {Result: cache}},
		ContextCompaction: &cloudAgentContextCompaction{PiNative: native},
		RuntimeRunID:      "transient-run", readCacheExecution: true,
		ActiveTaskID: "task", PiModelStepFingerprint: "fingerprint",
		Calls: []cloudAgentCall{{ID: "call"}}, CallIndex: 2,
	}
	checkpoint, err := piStateCheckpoint(&state)
	if err != nil {
		t.Fatal(err)
	}
	next, err := pi.ApplyFailureRecovery(checkpoint, "task", pi.FailureRetry{EmptyNudged: 1}, pi.TurnDecision{Status: "continue", Nudge: "retry"}, true)
	if err != nil {
		t.Fatal(err)
	}
	err = piAdoptCheckpoint(next,
		piCheckpointTarget("emptyOutputNudged", &state.EmptyOutputNudged),
		piCheckpointTarget("piModelFailureNudge", &state.PiModelFailureNudge),
		piCheckpointTarget("activeTaskId", &state.ActiveTaskID),
		piCheckpointTarget("calls", &state.Calls), piCheckpointTarget("callIndex", &state.CallIndex))
	if err != nil {
		t.Fatal(err)
	}
	if state.EmptyOutputNudged != 1 || state.PiModelFailureNudge != "retry" || state.ActiveTaskID != "" || state.Calls != nil || state.CallIndex != 0 {
		t.Fatal("owned failure fields were not adopted, including null calls")
	}
	if state.Events[0].Payload["revision"] != large || state.Canonical.Messages[0]["revision"] != large {
		t.Fatal("unowned int64 values lost precision or their Go type")
	}
	if !reflect.DeepEqual(state.Events[0].Payload, payload) || !reflect.DeepEqual(state.Canonical.Messages[0], message) || !bytes.Equal(state.ToolReadResults["read"].Result, cache) {
		t.Fatal("unowned event, canonical or cache payload changed")
	}
	state.Events[0].Payload["identity"] = true
	if payload["identity"] != true {
		t.Fatal("event map identity changed")
	}
	state.Canonical.Messages[0]["identity"] = true
	if message["identity"] != true {
		t.Fatal("canonical message identity changed")
	}
	if state.RuntimeRunID != "transient-run" || !state.readCacheExecution || !state.Canonical.PassReasoning || state.ContextCompaction.PiNative != native || !bytes.Equal(native.Preparation, []byte(`{"frozen":true}`)) {
		t.Fatal("transient fields or hydrated native preparation changed")
	}
	err = piAdoptCheckpoint(agentruntime.Checkpoint{Raw: json.RawMessage(`{"canonical":{"toolChoice":"auto"}}`)}, piCheckpointTarget("canonical.toolChoice", &state.Canonical.ToolChoice))
	if err != nil || state.Canonical.ToolChoice != "auto" || state.Canonical.Messages[0]["revision"] != large || !state.Canonical.PassReasoning {
		t.Fatal("nested adoption must only replace canonical.toolChoice", err)
	}
}

func TestPiCheckpointAdoptionRejectsInvalidFieldsAtomically(t *testing.T) {
	state := cloudAgentRuntime{ReadToolCalls: 7, CallIndex: 2}
	checkpoint := agentruntime.Checkpoint{Raw: json.RawMessage(`{"readToolCalls":8,"callIndex":"invalid"}`)}
	err := piAdoptCheckpoint(checkpoint, piCheckpointTarget("readToolCalls", &state.ReadToolCalls), piCheckpointTarget("callIndex", &state.CallIndex))
	if err == nil || state.ReadToolCalls != 7 || state.CallIndex != 2 {
		t.Fatal("invalid adoption must leave all targets untouched")
	}
}
