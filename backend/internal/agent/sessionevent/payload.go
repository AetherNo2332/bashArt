package sessionevent

import (
	"bytes"
	"encoding/json"
)

// NormalizePayload decodes JSON with json.Number precision, converts exact
// integers to int, keeps larger integers as int64, and re-encodes the result.
// It never returns an untyped map at the package boundary.
func NormalizePayload(raw json.RawMessage) (json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return json.Marshal(normalizePayloadValue(value))
}

// Event numbers retain int64 when int cannot represent them, unlike metrics.
func normalizePayloadValue(value any) any {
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
			result[key] = normalizePayloadValue(item)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			result[index] = normalizePayloadValue(item)
		}
		return result
	default:
		return value
	}
}
