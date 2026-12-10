package context

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProjectCheckpointPreservesNativeTailAndCancelledStatus(t *testing.T) {
	tail := json.RawMessage(`{"role":"assistant","content":null,"tool_calls":[{"id":"call-1"}],"providerField":17}`)
	result, err := ProjectCheckpoint(CheckpointProjectionFacts{
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"original"}`), tail},
		Transition: CheckpointTransitionFacts{Checkpoint: Checkpoint{Version: Version}, Mode: "pi-native",
			CurrentStatus: "cancelled", Pending: true, Resume: true, PiOperationID: "operation", FirstKeptIndex: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Transition.Status != "cancelled" || result.Transition.CountIncrement != 1 {
		t.Fatalf("terminal transition changed: %+v", result.Transition)
	}
	if len(result.Messages) != 3 || string(result.Messages[2]) != string(tail) {
		t.Fatalf("native tail lost protocol fields: %s", result.Messages)
	}
	if len(result.Events) != 2 || result.Events[0].Type != "context_transition" || result.Events[1].Type != "context_compacted" {
		t.Fatalf("events = %+v", result.Events)
	}
}

func TestFallbackFromEventsUsesPendingTurnsAndFiltersSkillReads(t *testing.T) {
	turns := 9
	result, err := FallbackFromEvents(FallbackFacts{Messages: []HistoryMessage{{Role: "user", Content: "keep current goal"}}}, []EventFact{
		{Type: "tool_completed", Seq: 1, Payload: json.RawMessage(`{"toolName":"skills_load","summary":"do not retain"}`)},
		{Type: "generation_task_created", Seq: 2, Payload: json.RawMessage(`{"taskId":"task-1"}`)},
	}, &turns)
	if err != nil {
		t.Fatal(err)
	}
	if result.CompactedTurnCount != turns || len(result.OperationHistory) != 1 || !strings.Contains(result.OperationHistory[0], "task-1") {
		t.Fatalf("fallback = %+v", result)
	}
}

func TestProjectMessagesDoesNotTreatMultimodalContentAsText(t *testing.T) {
	result, err := ProjectMessages([]json.RawMessage{json.RawMessage(`{"role":"user","content":[{"type":"image_url"}],"agentContextSource":"runtime"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if result[0].History.ContentValid || !result[0].History.Transient {
		t.Fatalf("history = %+v", result[0].History)
	}
}
