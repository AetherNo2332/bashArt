package bootstrap

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/sessionevent"
)

func cloudAgentBoundEventPayload(payload map[string]any) map[string]any {
	raw, err := json.Marshal(payload)
	if err != nil {
		return payload
	}
	bounded, err := sessionevent.BoundPayload(raw, cloudAgentEventPayloadLimitBytes)
	if err != nil || len(raw) <= cloudAgentEventPayloadLimitBytes {
		return payload
	}
	var value map[string]any
	if json.Unmarshal(bounded, &value) != nil {
		return payload
	}
	if size, ok := value["payloadSlimmedBytes"].(float64); ok {
		value["payloadSlimmedBytes"] = int(size)
	}
	return value
}

func cloudAgentDecodeEventPayload(raw json.RawMessage) (map[string]any, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var payload map[string]any
	if err := decoder.Decode(&payload); err != nil {
		return nil, err
	}
	normalized, _ := cloudAgentNormalizeEventNumbers(payload).(map[string]any)
	return normalized, nil
}

func cloudAgentNormalizeEventNumbers(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if number, err := typed.Int64(); err == nil {
			if int64(int(number)) == number {
				return int(number)
			}
			return number
		}
		if number, err := typed.Float64(); err == nil {
			return number
		}
		return typed.String()
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			result[key] = cloudAgentNormalizeEventNumbers(item)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			result[index] = cloudAgentNormalizeEventNumbers(item)
		}
		return result
	default:
		return value
	}
}
