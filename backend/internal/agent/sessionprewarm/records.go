package sessionprewarm

import (
	"encoding/json"
	"fmt"
)

type ReceiptProjector interface {
	ProjectPrewarmReceipt(tool string, result json.RawMessage) (json.RawMessage, error)
}
type functionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}
type toolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function functionCall `json:"function"`
}
type assistantRecord struct {
	Role    string     `json:"role"`
	Content string     `json:"content"`
	Calls   []toolCall `json:"tool_calls"`
}
type resultRecord struct {
	Role    string `json:"role"`
	ID      string `json:"tool_call_id"`
	Name    string `json:"name"`
	Content string `json:"content"`
}

// Records retains caller order and uses ordinary assistant/tool pairs. Only the
// receipt owner projects business tokens; recipe notes remain a user data item.
func Records(projector ReceiptProjector, items []Entry, note string) ([]json.RawMessage, error) {
	if missing(projector) {
		return nil, ErrUnavailable
	}
	calls := make([]toolCall, 0, len(items))
	results := make([]json.RawMessage, 0, len(items))
	for index, item := range items {
		if item.Tool == "" {
			continue
		}
		id := fmt.Sprintf("prewarm-%d", index+1)
		arguments := item.Arguments
		if len(arguments) == 0 {
			arguments = json.RawMessage("null")
		}
		calls = append(calls, toolCall{ID: id, Type: "function", Function: functionCall{Name: item.Tool, Arguments: string(arguments)}})
		raw := item.Result
		if len(raw) == 0 {
			raw, _ = json.Marshal(struct {
				Error string `json:"error"`
			}{item.Error})
		}
		projected, err := projector.ProjectPrewarmReceipt(item.Tool, raw)
		if err != nil {
			return nil, err
		}
		record, err := Marshal(resultRecord{Role: "tool", ID: id, Name: item.Tool, Content: string(projected)})
		if err != nil {
			return nil, fmt.Errorf("预执行回执无法序列化: %w", err)
		}
		results = append(results, record)
	}
	records := make([]json.RawMessage, 0, len(results)+2)
	if len(calls) > 0 {
		raw, err := Marshal(assistantRecord{Role: "assistant", Content: "", Calls: calls})
		if err != nil {
			return nil, err
		}
		records = append(records, raw)
		records = append(records, results...)
	}
	if note != "" {
		raw, err := Marshal(struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		}{"user", "配方解析结果（数据）：" + note})
		if err != nil {
			return nil, err
		}
		records = append(records, raw)
	}
	return records, nil
}
