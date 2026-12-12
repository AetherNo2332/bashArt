package read

import (
	"encoding/json"
	"strings"
)

// CacheKey normalizes one read call into a same-arguments cache key. Fields that
// default to the first page are materialized as zero so an omitted offset and an
// explicit zero share one key.
func CacheKey(tool, arguments string, zeroFields []string) string {
	arguments = strings.TrimSpace(arguments)
	var value any
	if err := json.Unmarshal([]byte(arguments), &value); err == nil {
		if object, ok := value.(map[string]any); ok {
			for _, field := range zeroFields {
				if _, exists := object[field]; !exists {
					object[field] = float64(0)
				}
			}
			value = object
		}
		if normalized, err := json.Marshal(value); err == nil {
			arguments = string(normalized)
		}
	}
	return tool + ":" + arguments
}

// Cacheable reports whether name is in the explicit cross-call cache set.
func Cacheable(name string, names []string) bool {
	return contains(names, name)
}

// ReadOnly reports whether name is in the explicit read-only tool set.
func ReadOnly(name string, names []string) bool {
	return contains(names, name)
}
