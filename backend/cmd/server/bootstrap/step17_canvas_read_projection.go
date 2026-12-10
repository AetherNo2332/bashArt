package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
)

func step17ReadProjection() canvasruntime.ReadProjection {
	return canvasruntime.ReadProjection{Characters: projectagent.CharacterReadHost{}, Observed: func(raw json.RawMessage) bool {
		cache, ok := mediaflow.DecodeVisionCache(raw)
		var value struct {
			Stale bool `json:"stale"`
		}
		return ok && json.Unmarshal(cache, &value) == nil && !value.Stale
	}}
}
func newStep17CanvasReadRevision(repo *repository.Repository) (runops.CanvasRevisionReader, error) {
	if repo == nil {
		return nil, runops.ErrUnavailable
	}
	return step17CanvasRevision{repo}, nil
}

// canvasRuleLegacyResult preserves the slice element types that the legacy
// in-process Director result exposed before the domain port moved to
// json.RawMessage. Callers outside this compatibility layer should use the
// transport-neutral canvasRuleResult.
func canvasRuleLegacyResult(raw json.RawMessage, err error) (any, error) {
	result, err := canvasRuleResult(raw, err)
	if err != nil {
		return nil, err
	}
	return normalizeCanvasRuleLegacyValue(result), nil
}

func canvasRuleLegacyArrangeResult(raw json.RawMessage, err error) (any, error) {
	value, err := canvasRuleLegacyResult(raw, err)
	if err != nil {
		return nil, err
	}
	result, _ := value.(map[string]any)
	for _, key := range []string{"moved", "wouldMove"} {
		if number, ok := result[key].(float64); ok && number == float64(int(number)) {
			result[key] = int(number)
		}
	}
	for _, key := range []string{"groups", "nodeIds", "skipped"} {
		if items, ok := result[key].([]any); ok {
			values := make([]string, 0, len(items))
			for _, item := range items {
				if text, ok := item.(string); ok {
					values = append(values, text)
				}
			}
			result[key] = values
		}
	}
	return result, nil
}

func canvasRuleLegacyPreflightResult(raw json.RawMessage, err error) (any, error) {
	value, err := canvasRuleLegacyResult(raw, err)
	if err != nil {
		return nil, err
	}
	result, _ := value.(map[string]any)
	for _, key := range []string{"failed", "warnings", "total"} {
		if number, ok := result[key].(float64); ok && number == float64(int(number)) {
			result[key] = int(number)
		}
	}
	if items, ok := result["items"].([]map[string]any); ok {
		for _, item := range items {
			if number, ok := item["index"].(float64); ok && number == float64(int(number)) {
				item["index"] = int(number)
			}
			if issues, ok := item["issues"].([]any); ok {
				values := make([]string, 0, len(issues))
				for _, issue := range issues {
					if text, ok := issue.(string); ok {
						values = append(values, text)
					}
				}
				item["issues"] = values
			}
		}
		result["items"] = items
	}
	if issues, ok := result["budgetIssues"].([]any); ok {
		values := make([]string, 0, len(issues))
		for _, issue := range issues {
			if text, ok := issue.(string); ok {
				values = append(values, text)
			}
		}
		result["budgetIssues"] = values
	}
	return result, nil
}

func normalizeCanvasRuleLegacyValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			result[key] = normalizeCanvasRuleLegacyValue(item)
		}
		return result
	case []any:
		items := make([]any, len(typed))
		objects := make([]map[string]any, 0, len(typed))
		allObjects := len(typed) > 0
		for index, item := range typed {
			normalized := normalizeCanvasRuleLegacyValue(item)
			items[index] = normalized
			object, ok := normalized.(map[string]any)
			if !ok {
				allObjects = false
			} else if allObjects {
				objects = append(objects, object)
			}
		}
		if allObjects {
			return objects
		}
		return items
	default:
		return value
	}
}
