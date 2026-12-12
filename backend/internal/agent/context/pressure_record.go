package context

import (
	"encoding/json"

	"yingce/backend/internal/kernel"
)

type PressureRecordFacts struct {
	RequestID   string
	Model       string
	ChannelID   string
	Signature   string
	RunID       string
	WindowKnown bool
	Pressure    Pressure
	Metrics     MetricInput
}

// PressureRecord describes the frozen reading of the request actually sent.
// Image delivery bookkeeping and tool disclosure belong to their own owners.
type PressureRecord struct {
	Breakdown    json.RawMessage
	Events       []ContextEvent
	WindowKnown  bool
	Estimate     int
	Pressure     Pressure
	SourceBytes  int
	Signature    string
	Model        string
	ChannelID    string
	WindowTokens int
}

type resolvedWindow struct {
	Window int    `json:"contextWindowTokens"`
	Usable int    `json:"usableInputTokens"`
	Source string `json:"source"`
}

func WindowResolvedEvent(runID string, known bool, pressure Pressure) (ContextEvent, bool) {
	if runID == "" || known || !pressure.ModelLimitConfigured {
		return ContextEvent{}, false
	}
	raw, _ := json.Marshal(struct {
		Kind   string         `json:"kind"`
		Reason string         `json:"reason"`
		After  resolvedWindow `json:"after"`
		Text   string         `json:"text"`
	}{Kind: "window_resolved", Reason: "window_resolved", After: resolvedWindow{
		pressure.ContextWindowTokens, pressure.UsableInputTokens, kernel.FirstNonEmpty(pressure.BudgetSource, "channel-model")}, Text: "模型窗口已识别：读数改用窗口口径，这不是上下文变少"})
	return ContextEvent{Type: "context_transition", Payload: raw}, true
}

// RecordPressure freezes breakdown and emits window resolution before pressure,
// matching the request enqueue order. Anchor expiration must run before this API.
func RecordPressure(facts PressureRecordFacts) (PressureRecord, error) {
	input := facts.Metrics
	input.FrozenBreakdown = nil
	breakdown, err := BreakdownPayload(input)
	if err != nil {
		return PressureRecord{}, err
	}
	input.FrozenBreakdown = breakdown
	payload := pressurePayload(facts.Pressure, &input)
	payload["requestId"] = facts.RequestID
	payload["step"] = input.Step + 1
	raw, err := json.Marshal(payload)
	if err != nil {
		return PressureRecord{}, err
	}
	result := PressureRecord{Breakdown: breakdown, WindowKnown: facts.WindowKnown, Estimate: facts.Pressure.EstimatedInputTokens,
		Pressure: facts.Pressure, SourceBytes: facts.Pressure.SourceBytes, Signature: facts.Signature,
		Model: facts.Model, ChannelID: facts.ChannelID, WindowTokens: facts.Pressure.ContextWindowTokens}
	if event, ok := WindowResolvedEvent(facts.RunID, facts.WindowKnown, facts.Pressure); ok {
		result.WindowKnown = true
		result.Events = append(result.Events, event)
	}
	result.Events = append(result.Events, ContextEvent{Type: "context_pressure", Payload: raw})
	return result, nil
}

// RequestPressure owns capacity resolution and fallback pressure measurement.
func RequestPressure(port BudgetPort, selection BudgetSelection, envelope json.RawMessage, prompt string) Pressure {
	promptLimit := 0
	if !missingContextPort(port) {
		if capacity, ok := port.ChannelCapacity(selection.ChannelID, selection.ChannelModelKey); ok {
			promptLimit = capacity.PromptMaxChars
		}
	}
	resolved, configured := ResolvedBudget(port, selection)
	return MeasurePressure(envelope, prompt, RequestBudget(port, selection), resolved, configured, promptLimit)
}
