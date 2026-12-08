package storyboard

import (
	"fmt"
	"strings"
)

// text mirrors the canvas document string projection: numbers and other
// scalars become their fmt form, nil becomes empty.
func text(value any) string {
	if value == nil {
		return ""
	}
	result := strings.TrimSpace(fmt.Sprint(value))
	if result == "<nil>" {
		return ""
	}
	return result
}

// mapsOf reads an untyped document list into maps, ignoring other elements.
func mapsOf(value any) []map[string]any {
	result := []map[string]any{}
	switch items := value.(type) {
	case []any:
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				result = append(result, m)
			}
		}
	case []map[string]any:
		result = append(result, items...)
	}
	return result
}

func mapsAsAny(items []map[string]any) []any {
	result := make([]any, 0, len(items))
	for _, item := range items {
		result = append(result, item)
	}
	return result
}
