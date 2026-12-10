package runops

import (
	"strings"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/generation"
)

// ResponsesStopReason projects the Responses status and incomplete reason into
// the shared stop vocabulary. Callers own the raw wire map.
func ResponsesStopReason(status string, response map[string]interface{}) string {
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "" {
		status = strings.ToLower(strings.TrimSpace(generation.StringField(response, "status")))
	}
	reason := ""
	if details, ok := response["incomplete_details"].(map[string]interface{}); ok {
		reason = generation.StringField(details, "reason")
	}
	return agentruntime.CloudAgentResponsesStopReason(agentruntime.ResponsesStopFacts{Status: status, IncompleteReason: reason})
}

func ApplyStopReason(result map[string]interface{}, raw string) {
	if result == nil {
		return
	}
	reason := agentruntime.ResolveStopReason(raw)
	result["stopReason"] = reason.Raw
	result["stopReasonKind"] = reason.Kind
}

func ApplyStopFacts(result map[string]interface{}, terminalEventSeen, stopReasonPresent, streamDoneSeen bool) {
	if result == nil {
		return
	}
	result["terminalEventSeen"] = terminalEventSeen
	result["stopReasonPresent"] = stopReasonPresent
	result["streamDoneSeen"] = streamDoneSeen
}

// StopReasonEventPayload projects the typed step-stop payload into the exact
// model_step_stop wire keys. Field order is fixed by the literal below.
func StopReasonEventPayload(step int, taskID, raw, kind, disposition string, facts agentruntime.StepStopFacts, textBytes, reasoningBytes, toolCalls int) map[string]any {
	payload := agentruntime.CloudAgentStopReasonPayload(agentruntime.StopReasonPayloadInput{
		Step:           step,
		TaskID:         taskID,
		Reason:         agentruntime.StopReason{Raw: raw, Kind: kind},
		Disposition:    disposition,
		Facts:          facts,
		TextBytes:      textBytes,
		ReasoningBytes: reasoningBytes,
		ToolCalls:      toolCalls,
	})
	return map[string]any{
		"step":              payload.Step,
		"taskId":            payload.TaskID,
		"stopReason":        payload.StopReason,
		"stopReasonKind":    payload.StopReasonKind,
		"terminalEventSeen": payload.TerminalEventSeen,
		"stopReasonPresent": payload.StopReasonPresent,
		"streamDoneSeen":    payload.StreamDoneSeen,
		"truncated":         payload.Truncated,
		"partialAnswer":     payload.PartialAnswer,
		"disposition":       payload.Disposition,
		"textBytes":         payload.TextBytes,
		"reasoningBytes":    payload.ReasoningBytes,
		"toolCalls":         payload.ToolCalls,
	}
}
