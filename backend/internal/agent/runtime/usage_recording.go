package runtime

import (
	"encoding/json"
	"errors"
)

// UsageMeasurement tells the pressure owner which provider measurement to use.
// It does not redefine pressure/breakdown DTOs owned by agent/context.
type UsageMeasurement struct {
	Anchor               *TokenAnchor
	EstimatedInputTokens int
}

type UsagePressurePort interface {
	CompletedRequestPressure(UsageMeasurement) (json.RawMessage, error)
}

type UsageRecording struct {
	Decision UsageDecision
	Events   []RuntimeEvent
}

// PlanUsageRecording freezes anchor mutations until the host accepts the whole
// result. Pressure serialization failure must not consume the task's one record.
func PlanUsageRecording(port UsagePort, pressure UsagePressurePort, request UsageRequest) (UsageRecording, error) {
	if request.Anchor != nil {
		copy := *request.Anchor
		request.Anchor = &copy
	}
	result := UsageRecording{Decision: UsageAnchor(port, request)}
	decision := result.Decision
	if decision.HasTransition {
		raw, err := json.Marshal(struct {
			Kind   string `json:"kind"`
			Reason string `json:"reason"`
			Text   string `json:"text"`
		}{decision.Transition.Kind, decision.Transition.Reason, decision.Transition.Text})
		if err != nil {
			return UsageRecording{}, err
		}
		result.Events = append(result.Events, RuntimeEvent{Kind: "context_transition", Payload: raw})
	}
	if !decision.Recorded {
		return result, nil
	}
	if pressure == nil {
		return UsageRecording{}, errors.New("Agent usage pressure port unavailable")
	}
	raw, err := pressure.CompletedRequestPressure(UsageMeasurement{Anchor: decision.Anchor,
		EstimatedInputTokens: request.EstimatedTokens})
	if err != nil {
		return UsageRecording{}, err
	}
	// Preserve numeric wire precision and all pressure-owner fields.
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return UsageRecording{}, err
	}
	if payload == nil {
		return UsageRecording{}, errors.New("Agent usage pressure must be an object")
	}
	payload["phase"] = json.RawMessage(`"after_request"`)
	payload["requestId"], _ = json.Marshal(decision.Anchor.TaskID)
	payload["step"], _ = json.Marshal(decision.Anchor.Step)
	payload["providerMeasurementScope"] = json.RawMessage(`"completed_request"`)
	raw, err = json.Marshal(payload)
	if err != nil {
		return UsageRecording{}, err
	}
	result.Events = append(result.Events, RuntimeEvent{Kind: "context_pressure", Payload: raw})
	return result, nil
}

// selectionAnchorRoute retains a logical selection's resolved provider route;
// selection IDs alone do not prove that the provider model changed.
func selectionAnchorRoute(selection ModelSelection, anchor *TokenAnchor) (string, string) {
	model, channel := selection.ChannelModelKey, selection.ChannelID
	if model == "" {
		model = selection.Model
	}
	if (selection.LogicalModelID != "" || channel == "") && anchor != nil {
		model, channel = anchor.Model, anchor.ChannelID
	}
	return model, channel
}

type AnchorExpiryRequest struct {
	Selection                ModelSelection
	LastModel, LastChannelID string
}

func PlanAnchorExpiry(anchor *TokenAnchor, request AnchorExpiryRequest) UsageRecording {
	model, channel := request.LastModel, request.LastChannelID
	if model == "" && channel == "" {
		model, channel = selectionAnchorRoute(request.Selection, anchor)
	} else {
		if model == "" {
			model = request.Selection.Model
		}
		if channel == "" {
			channel = request.Selection.ChannelID
		}
	}
	// No task ID means expiry only: UsageAnchor never queries a usage port.
	result, _ := PlanUsageRecording(nil, nil, UsageRequest{Anchor: anchor, Model: model, ChannelID: channel})
	return result
}
