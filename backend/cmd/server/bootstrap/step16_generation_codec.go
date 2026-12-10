package bootstrap

import (
	"fmt"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/provider"
)

type canvasGenerationInput = generation.Input

func metadataString(values map[string]any, key string) string {
	return strings.TrimSpace(generation.StringField(values, key))
}
func metadataStringValues(value any) map[string]string {
	result := map[string]string{}
	values, ok := value.(map[string]any)
	if !ok {
		return result
	}
	for key, item := range values {
		result[key] = strings.TrimSpace(fmt.Sprint(item))
	}
	return result
}
func apiURL(base, path string) string { return provider.APIURL(base, path) }
