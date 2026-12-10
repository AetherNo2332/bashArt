package context

import (
	"encoding/json"
	"testing"
)

func TestRecordPressureFreezesActualRequestAndOrdersEvents(t *testing.T) {
	result, err := RecordPressure(PressureRecordFacts{RunID: "run", RequestID: "task", Model: "model", Signature: "signature",
		Pressure: Pressure{ModelLimitConfigured: true, ContextWindowTokens: 10000, UsableInputTokens: 8000, EstimatedInputTokens: 20},
		Metrics:  MetricInput{Step: 2, Messages: json.RawMessage(`[]`), Envelope: json.RawMessage(`{"messages":[]}`), Tools: json.RawMessage(`[]`), FrozenBreakdown: json.RawMessage(`{"stale":true}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.WindowKnown || len(result.Events) != 2 || result.Events[0].Type != "context_transition" || result.Events[1].Type != "context_pressure" {
		t.Fatalf("record = %+v", result)
	}
	var payload struct {
		RequestID string `json:"requestId"`
		Step      int    `json:"step"`
	}
	if err := json.Unmarshal(result.Events[1].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.RequestID != "task" || payload.Step != 3 || string(result.Breakdown) == `{"stale":true}` {
		t.Fatalf("payload = %+v, breakdown = %s", payload, result.Breakdown)
	}
}
