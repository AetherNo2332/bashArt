package bootstrap

import (
	"bytes"
	"encoding/json"
	"testing"
	"yingce/backend/internal/agent/sessionevent"
)

// Public run views carry owner JSON; checkpoint fixtures retain their private types.
func step18RunEvents(t *testing.T, source []cloudAgentEvent) []sessionevent.Event[json.RawMessage] {
	t.Helper()
	result := make([]sessionevent.Event[json.RawMessage], len(source))
	for index, event := range source {
		result[index] = step18RunEvent(t, event)
	}
	return result
}

func step18RunEvent(t *testing.T, event cloudAgentEvent) sessionevent.Event[json.RawMessage] {
	t.Helper()
	raw, err := json.Marshal(event.Payload)
	if err != nil {
		t.Fatal(err)
	}
	return sessionevent.Event[json.RawMessage]{EventID: event.EventID, RunID: event.RunID, Seq: event.Seq, Type: event.Type, Payload: raw, CreatedAt: event.CreatedAt}
}

func step18RunApproval(t *testing.T, raw json.RawMessage) *cloudAgentApproval {
	t.Helper()
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var approval *cloudAgentApproval
	if err := json.Unmarshal(raw, &approval); err != nil {
		t.Fatalf("decode public run approval: %v", err)
	}
	return approval
}

func step18RunPayload(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode public run event payload: %v", err)
	}
	return payload
}

func step18RunSkill(t *testing.T, raw json.RawMessage) cloudAgentSkill {
	t.Helper()
	var skill cloudAgentSkill
	if err := json.Unmarshal(raw, &skill); err != nil {
		t.Fatalf("decode public run skill: %v", err)
	}
	return skill
}

func step18RunSkills(t *testing.T, source []json.RawMessage) []cloudAgentSkill {
	t.Helper()
	if source == nil {
		return nil
	}
	result := make([]cloudAgentSkill, len(source))
	for index, raw := range source {
		result[index] = step18RunSkill(t, raw)
	}
	return result
}
