package previs

// NumberValue retains the Agent document number conversion. In particular,
// float32 and json.Number use fallback, while float64 NaN/Inf pass through.
func NumberValue(value any, fallback float64) float64 {
	if number, ok := safeNumber(value); ok {
		switch typed := number.(type) {
		case float64:
			return typed
		case int:
			return float64(typed)
		case int64:
			return float64(typed)
		}
	}
	return fallback
}

func safeNumber(value any) (any, bool) {
	switch number := value.(type) {
	case float64, float32, int, int64:
		return number, true
	default:
		return nil, false
	}
}

// BoolValue accepts a boolean without coercing strings or numeric values.
func BoolValue(value any, fallback bool) bool {
	if result, ok := value.(bool); ok {
		return result
	}
	return fallback
}

// AnyList accepts document arrays and typed path point arrays.
func AnyList(value any) []any {
	switch items := value.(type) {
	case []any:
		return items
	case [][]float64:
		result := make([]any, 0, len(items))
		for _, item := range items {
			result = append(result, item)
		}
		return result
	}
	return nil
}
