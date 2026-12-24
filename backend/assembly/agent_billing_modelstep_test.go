package assembly

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	taskapi "bashart/backend/capability/task/api"
)

// TestStoredModelStepResult_HasNoReasoningField pins the frozen B02 model-step
// contract: the Node ModelStepResult / PlatformModelStepResponse and the Go
// agentWorkerModelStepResponse carry text and tool calls only. Provider
// reasoning is intentionally not persisted; a reasoning key must not reappear in
// the durable Task result without a matching contract change on both sides.
func TestStoredModelStepResult_HasNoReasoningField(t *testing.T) {
	stored := storedModelStepResult{
		StepID: "ms_1", Text: "answer", StopReason: "tool_use",
		ToolCalls: []map[string]any{{"call_id": "c1", "name": "t1", "args": map[string]any{}}},
	}
	stored.Usage.InputTokens = 11
	stored.Usage.OutputTokens = 7
	body, err := json.Marshal(stored)
	if err != nil {
		t.Fatalf("marshal stored result: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("unmarshal stored result: %v", err)
	}
	if _, ok := raw["reasoning"]; ok {
		t.Fatalf("stored model-step result unexpectedly carries reasoning: %s", body)
	}
	wantKeys := []string{"step_id", "stop_reason", "text", "tool_calls", "usage"}
	gotKeys := make([]string, 0, len(raw))
	for key := range raw {
		gotKeys = append(gotKeys, key)
	}
	sort.Strings(gotKeys)
	if !reflect.DeepEqual(gotKeys, wantKeys) {
		t.Fatalf("stored result keys = %v, want %v", gotKeys, wantKeys)
	}
	if _, ok := reflect.TypeOf(agentWorkerModelStepOutput{}).FieldByName("Reasoning"); ok {
		t.Fatal("agentWorkerModelStepOutput must not carry reasoning: frozen model-step frames cannot carry it")
	}

	snap := taskapi.TaskSnapshot{Result: body, Billing: taskapi.Billing{Charged: 42}}
	out, err := modelStepOutputFromTask(snap, "ms_1")
	if err != nil {
		t.Fatalf("modelStepOutputFromTask: %v", err)
	}
	if out.StepID != "ms_1" || out.Text != "answer" || out.StopReason != "tool_use" ||
		len(out.ToolCalls) != 1 || out.Usage.InputTokens != 11 || out.Usage.OutputTokens != 7 || out.CostMicrocredits != 42 {
		t.Fatalf("model-step output = %+v", out)
	}

	// A durable result that still contains a reasoning key (written before the
	// dead field was removed) decodes exactly like one without it: the output
	// has no field for it and text/stop reason/usage are unchanged.
	legacy := taskapi.TaskSnapshot{
		Result:  json.RawMessage(`{"step_id":"ms_1","text":"answer","reasoning":"hidden","stop_reason":"stop","usage":{"input_tokens":3,"output_tokens":2}}`),
		Billing: taskapi.Billing{Charged: 5},
	}
	legacyOut, err := modelStepOutputFromTask(legacy, "ms_1")
	if err != nil {
		t.Fatalf("legacy result decode: %v", err)
	}
	if legacyOut.Text != "answer" || legacyOut.StopReason != "stop" ||
		legacyOut.Usage.InputTokens != 3 || legacyOut.Usage.OutputTokens != 2 || legacyOut.CostMicrocredits != 5 {
		t.Fatalf("legacy model-step output = %+v", legacyOut)
	}
}

func TestAgentModelStepReasoningCanonicalVocabulary(t *testing.T) {
	for _, valid := range []string{"", "off", "minimal", "low", "medium", "high", "xhigh", "max"} {
		if !agentModelStepReasoningCanonical(valid) {
			t.Errorf("canonical reasoning level %q rejected", valid)
		}
	}
	for _, invalid := range []string{"balanced", "HIGH", "none", "on", "auto"} {
		if agentModelStepReasoningCanonical(invalid) {
			t.Errorf("non-canonical reasoning level %q accepted", invalid)
		}
	}
}
