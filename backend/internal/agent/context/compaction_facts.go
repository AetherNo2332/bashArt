package context

import "encoding/json"

type EventFact struct {
	Type    string
	Seq     int64
	Payload json.RawMessage
}

var compactionFactKeys = []string{"toolName", "callId", "nodeId", "nodeIds", "referenceNodeIds", "taskId", "title", "summary", "status", "decision", "phase", "taskSubmitted", "reason", "operation"}
var compactionResultKeys = []string{"nodeId", "nodeIds", "referenceNodeIds", "taskId", "title", "summary", "status", "phase", "taskSubmitted"}

func compactionFactIncluded(kind string) bool {
	switch kind {
	case "tool_completed", "tool_failed", "generation_task_created", "approval_decided", "run_failed", "canvas_updated":
		return true
	}
	return false
}
func rawFactString(raw json.RawMessage) string {
	var value string
	_ = json.Unmarshal(raw, &value)
	return value
}
func compactionCanvasFacts(payload map[string]json.RawMessage, fact map[string]json.RawMessage) {
	var actions []struct {
		NodeID string `json:"nodeId"`
	}
	_ = json.Unmarshal(payload["actions"], &actions)
	ids := []string{}
	seen := map[string]bool{}
	for _, action := range actions {
		if action.NodeID != "" && !seen[action.NodeID] {
			seen[action.NodeID] = true
			ids = append(ids, action.NodeID)
			if len(ids) == 3 {
				break
			}
		}
	}
	if len(ids) > 0 {
		fact["nodeIds"], _ = json.Marshal(ids)
	}
	if string(payload["requiresRefresh"]) == "true" {
		fact["requiresRefresh"] = json.RawMessage("true")
	}
}
func CompactionEventFacts(events []EventFact) ([]json.RawMessage, error) {
	result := make([]json.RawMessage, 0, min(200, len(events)))
	for _, event := range events[max(0, len(events)-200):] {
		if !compactionFactIncluded(event.Type) {
			continue
		}
		var payload map[string]json.RawMessage
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return nil, err
		}
		if rawFactString(payload["toolName"]) == "skills_load" {
			continue
		}
		kind, _ := json.Marshal(event.Type)
		seq, _ := json.Marshal(event.Seq)
		fact := map[string]json.RawMessage{"event": kind, "seq": seq}
		for _, key := range compactionFactKeys {
			if value, ok := payload[key]; ok {
				fact[key] = value
			}
		}
		var nested map[string]json.RawMessage
		_ = json.Unmarshal(payload["result"], &nested)
		for _, key := range compactionResultKeys {
			if value, ok := nested[key]; ok {
				fact[key] = value
			}
		}
		if event.Type == "canvas_updated" {
			compactionCanvasFacts(payload, fact)
		}
		raw, err := json.Marshal(fact)
		if err != nil {
			return nil, err
		}
		result = append(result, raw)
	}
	return result, nil
}
