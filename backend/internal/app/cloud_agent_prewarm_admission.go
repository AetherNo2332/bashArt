package app

import (
	"encoding/json"
	"fmt"
)

// prepareCloudAgentRunPrewarm runs only admitted business reads. Records are
// ordinary canonical assistant/tool pairs, consumed by the existing Pi history
// and compaction paths; they are not a new protected context frame.
func (s *Service) prepareCloudAgentRunPrewarm(draft *cloudAgentRunDraft) error {
	items, cache, ledger, err := s.cloudAgentPrewarmExecute(draft.userID, draft.req,
		string(draft.req.Prewarm), draft.req.PrewarmItems, true, draft.skillSnapshots)
	if err != nil {
		return err
	}
	draft.prewarmCache, draft.prewarmLedger = cache, ledger
	state := &cloudAgentRuntime{}
	records, err := cloudAgentCanonicalPrewarmRecords(state, items, draft.req.PresetNote)
	if err != nil {
		return err
	}
	draft.prewarmSnapshotHashes = state.ServerSnapshotHashes
	if len(records) == 0 {
		return nil
	}
	last := len(draft.canonical.Messages)
	if last > 0 && stringField(draft.canonical.Messages[last-1], "role") == "user" {
		last--
	}
	messages := append([]map[string]any{}, draft.canonical.Messages[:last]...)
	messages = append(messages, records...)
	draft.canonical.Messages = append(messages, draft.canonical.Messages[last:]...)
	return nil
}

func cloudAgentCanonicalPrewarmRecords(state *cloudAgentRuntime, items []map[string]any, note string) ([]map[string]any, error) {
	calls := make([]map[string]any, 0, len(items))
	results := make([]map[string]any, 0, len(items))
	for index, item := range items {
		name := stringField(item, "tool")
		if name == "" {
			continue
		}
		id := fmt.Sprintf("prewarm-%d", index+1)
		arguments, _ := json.Marshal(item["arguments"])
		calls = append(calls, map[string]any{"id": id, "type": "function",
			"function": map[string]any{"name": name, "arguments": string(arguments)}})
		result, ok := item["result"]
		if !ok {
			result = map[string]any{"error": item["error"]}
		}
		// Prewarm stores raw JSON to enforce its byte budget. Decode before the
		// ordinary receipt projector so tokens cannot bypass the model boundary.
		if raw, ok := result.(json.RawMessage); ok {
			if err := json.Unmarshal(raw, &result); err != nil {
				return nil, fmt.Errorf("预执行结果无法解析: %w", err)
			}
		}
		result = cloudAgentReceiptForAgentWithState(state, name, result, nil)
		encoded, err := marshalJSONNoHTMLEscape(result)
		if err != nil {
			return nil, fmt.Errorf("预执行回执无法序列化: %w", err)
		}
		results = append(results, map[string]any{"role": "tool", "tool_call_id": id, "name": name, "content": string(encoded)})
	}
	records := make([]map[string]any, 0, len(results)+2)
	if len(calls) > 0 {
		records = append(records, map[string]any{"role": "assistant", "content": "", "tool_calls": calls})
		records = append(records, results...)
	}
	if note != "" {
		records = append(records, map[string]any{"role": "user", "content": "配方解析结果（数据）：" + note})
	}
	return records, nil
}
