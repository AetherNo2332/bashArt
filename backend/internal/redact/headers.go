package redact

// Headers 返回脱敏后的头集合；键名大小写不敏感，非敏感头保留原值。
func Headers(values map[string][]string) map[string][]string {
	if values == nil {
		return nil
	}
	out := make(map[string][]string, len(values))
	for key, list := range values {
		if IsSensitiveKey(key) {
			out[key] = []string{Placeholder}
			continue
		}
		out[key] = append([]string(nil), list...)
	}
	return out
}

// HeaderValue 对单个头值脱敏；非敏感头原样返回。
func HeaderValue(key, value string) string {
	if IsSensitiveKey(key) {
		return Placeholder
	}
	return value
}
