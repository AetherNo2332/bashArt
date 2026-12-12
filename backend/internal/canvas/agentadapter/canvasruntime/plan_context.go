package canvasruntime

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/checkpointpatch"
	agentcontext "yingce/backend/internal/agent/context"
)

// PlanContext changes only the two canonical fields that contain plan context.
// Unknown checkpoint and canonical fields remain byte-preserved JSON values.
func PlanContext(checkpoint json.RawMessage, plan []PlanItem) ([]checkpointpatch.Change, error) {
	var state struct {
		Canonical map[string]json.RawMessage `json:"canonical"`
	}
	if err := json.Unmarshal(checkpoint, &state); err != nil {
		return nil, err
	}
	if state.Canonical == nil {
		return nil, BadAuthRequest("运行检查点缺少 canonical")
	}
	var system string
	if err := json.Unmarshal(state.Canonical["systemPrompt"], &system); err != nil {
		return nil, err
	}
	if index := strings.Index(system, cloudAgentPlanBlockMarker); index >= 0 {
		system = system[:index]
	}
	var messages []json.RawMessage
	if raw := state.Canonical["messages"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &messages); err != nil {
			return nil, err
		}
	}
	if len(messages) > 0 && isPlanContext(messages[len(messages)-1]) {
		messages = messages[:len(messages)-1]
	}
	if len(plan) > 0 {
		body, err := json.Marshal(struct {
			Source string     `json:"source"`
			Kind   string     `json:"kind"`
			Items  []PlanItem `json:"items"`
		}{"runtime", "plan_state", plan})
		if err != nil {
			return nil, err
		}
		message, err := json.Marshal(agentcontext.RuntimeMessage(body))
		if err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	nextSystem, err := json.Marshal(system)
	if err != nil {
		return nil, err
	}
	nextMessages, err := json.Marshal(messages)
	if err != nil {
		return nil, err
	}
	return []checkpointpatch.Change{
		{Path: []string{"canonical", "systemPrompt"}, Before: state.Canonical["systemPrompt"], After: nextSystem},
		{Path: []string{"canonical", "messages"}, Before: state.Canonical["messages"], After: nextMessages},
	}, nil
}

func isPlanContext(raw json.RawMessage) bool {
	var message struct {
		Role    string          `json:"role"`
		Source  string          `json:"agentContextSource"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &message) != nil || message.Role != "user" || message.Source != "runtime" {
		return false
	}
	var text string
	if json.Unmarshal(message.Content, &text) != nil {
		return false
	}
	var context struct {
		Kind string `json:"kind"`
	}
	return json.Unmarshal([]byte(strings.TrimPrefix(text, agentcontext.RuntimeContextMarker)), &context) == nil && context.Kind == "plan_state"
}

// PlanUpdateChanges validates before publishing a replacement plan or receipt.
func PlanUpdateChanges(checkpoint json.RawMessage, call Call) ([]checkpointpatch.Change, json.RawMessage, error) {
	update, err := ParsePlanUpdate(call)
	if err != nil {
		return nil, nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint, &fields); err != nil {
		return nil, nil, err
	}
	if fields == nil {
		return nil, nil, BadAuthRequest("运行检查点必须是 JSON 对象")
	}
	plan, err := json.Marshal(update.Items)
	if err != nil {
		return nil, nil, err
	}
	receipt, err := json.Marshal(update)
	if err != nil {
		return nil, nil, err
	}
	return []checkpointpatch.Change{{Path: []string{"plan"}, Before: fields["plan"], After: plan}}, receipt, nil
}
