package bootstrap

import (
	"fmt"
	"strings"
	"yingce/backend/internal/kernel"
)

func ptr[T any](value T) *T {
	return kernel.Ptr(value)
}

func defaultString(value string, fallback string) string {
	return kernel.DefaultString(value, fallback)
}

func firstNonEmpty(values ...string) string {
	return kernel.FirstNonEmpty(values...)
}

func newID() string {
	return kernel.NewID()
}

func stringSlice(value any) []string {
	items, ok := value.([]interface{})
	if !ok {
		text := stringValue(value)
		if text == "" {
			return nil
		}
		return []string{text}
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
			result = append(result, text)
		}
	}
	return result
}
