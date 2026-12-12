package text

import (
	"strings"
)

type TextResult struct {
	Text      string
	Reasoning string
	Usage     map[string]any
}

func ProviderResultUsage(result map[string]interface{}) map[string]any {
	if usage, ok := result["usage"].(map[string]any); ok {
		return usage
	}
	return nil
}

func ProviderTextTaskResult(result TextResult) map[string]interface{} {
	payload := map[string]interface{}{"mode": "text", "text": result.Text}
	if strings.TrimSpace(result.Reasoning) != "" {
		payload["reasoning"] = result.Reasoning
	}
	AttachPiUsage(payload, ProjectManifestUsage(result.Usage))
	return payload
}

func ApplyTextOutputLimit(body map[string]interface{}, limit int, field string) {
	if limit > 0 {
		body[field] = limit
	}
}
