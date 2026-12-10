package runtime

import (
	"encoding/json"
	"errors"
	"testing"
)

type recordingUsageStub struct{ calls int }

func (s *recordingUsageStub) TaskRoute(string) (string, string, bool) {
	return "new-model", "route", true
}
func (s *recordingUsageStub) TaskUsage(string) (UsageFact, bool) {
	s.calls++
	return UsageFact{InputTokens: 9007199254740993, Model: "new-model", ChannelID: "route"}, true
}

type recordingPressureStub struct{ fail bool }

func (s recordingPressureStub) CompletedRequestPressure(m UsageMeasurement) (json.RawMessage, error) {
	if s.fail {
		return nil, errors.New("pressure unavailable")
	}
	return json.Marshal(struct {
		InputTokens int64 `json:"inputTokens"`
	}{m.Anchor.InputTokens})
}

func TestUsageRecordingPlansExpiryBeforeMeasurementWithoutMutatingAnchor(t *testing.T) {
	anchor := &TokenAnchor{TaskID: "previous", Model: "old-model", Accepted: true}
	port := &recordingUsageStub{}
	request := UsageRequest{TaskID: "task", Operation: StepOperation, Anchor: anchor, Step: 3}
	result, err := PlanUsageRecording(port, recordingPressureStub{}, request)
	if err != nil {
		t.Fatal(err)
	}
	if !anchor.Accepted || anchor.RejectReason != "" || result.Decision.Anchor == anchor {
		t.Fatal("usage planning mutated original anchor")
	}
	if len(result.Events) != 2 || result.Events[0].Kind != "context_transition" || result.Events[1].Kind != "context_pressure" {
		t.Fatalf("event ordering = %#v", result.Events)
	}
	var payload struct {
		InputTokens int64  `json:"inputTokens"`
		Phase       string `json:"phase"`
		RequestID   string `json:"requestId"`
	}
	if err := json.Unmarshal(result.Events[1].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.InputTokens != 9007199254740993 || payload.Phase != "after_request" || payload.RequestID != "task" {
		t.Fatalf("measurement lost precision or scope: %#v", payload)
	}
	request.Anchor = result.Decision.Anchor
	duplicate, err := PlanUsageRecording(port, nil, request)
	if err != nil || duplicate.Decision.Recorded || port.calls != 1 {
		t.Fatalf("duplicate usage read: %#v, %v, calls=%d", duplicate, err, port.calls)
	}
}

func TestUsageSerializationFailureDoesNotConsumeAnchor(t *testing.T) {
	anchor := &TokenAnchor{TaskID: "previous", Model: "old-model", Accepted: true}
	_, err := PlanUsageRecording(&recordingUsageStub{}, recordingPressureStub{fail: true}, UsageRequest{TaskID: "task", Operation: StepOperation, Anchor: anchor})
	if err == nil || !anchor.Accepted || anchor.TaskID != "previous" {
		t.Fatalf("failed recording consumed anchor: %#v, %v", anchor, err)
	}
}

func TestLogicalSelectionExpiryKeepsResolvedProviderRoute(t *testing.T) {
	anchor := &TokenAnchor{Model: "provider-model", ChannelID: "route", Accepted: true}
	result := PlanAnchorExpiry(anchor, AnchorExpiryRequest{Selection: ModelSelection{LogicalModelID: "logical", Model: "alias"}})
	if result.Decision.HasTransition || !result.Decision.Anchor.Accepted || len(result.Events) != 0 {
		t.Fatalf("logical selection falsely expired anchor: %#v", result)
	}
}
