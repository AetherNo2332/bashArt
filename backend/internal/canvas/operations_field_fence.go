package canvas

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/canvas/capability"
)

// applyCanvasSetField dispatches on the capability declaration of the field.
// Undeclared/default fields keep whole-value CAS; high-water fields merge all
// three snapshots per prefix and reject malformed input.
func applyCanvasSetField(payload map[string]json.RawMessage, field capability.Field, value, beforeValue json.RawMessage, current any, exists bool) error {
	policy := field.MergePolicy.OrDefault()
	switch policy {
	case capability.MergePolicyExactCAS:
		if !canvasExpectedValueMatches(current, exists, beforeValue) && !canvasExpectedValueMatches(current, exists, value) {
			return canvasOperationConflict("画布字段 %q 已被其他写入修改", field.Path)
		}
		writeCanvasField(payload, field.Path, value)
		return nil
	case capability.MergePolicyHighWater:
		merged, err := mergeHighWaterCounters(field.Path, payload[field.Path], beforeValue, value)
		if err != nil {
			return err
		}
		payload[field.Path] = jsonRawValue(merged)
		return nil
	default:
		return fmt.Errorf("画布字段 %q 的合并策略 %q 未实现", field.Path, policy)
	}
}

func writeCanvasField(payload map[string]json.RawMessage, field string, value json.RawMessage) {
	if string(value) == "null" {
		delete(payload, field)
		return
	}
	payload[field] = append(json.RawMessage(nil), value...)
}

// mergeHighWaterCounters takes max per prefix across all snapshots for any
// field declared high-water. Malformed objects/numbers are rejected instead of
// silently dropping counters; null, empty objects and absent prefixes
// contribute nothing.
func mergeHighWaterCounters(label string, snapshots ...json.RawMessage) (map[string]int64, error) {
	merged := map[string]int64{}
	for _, raw := range snapshots {
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var counters map[string]int64
		if err := json.Unmarshal(raw, &counters); err != nil {
			return nil, fmt.Errorf("%s 格式无效: %w", label, err)
		}
		for prefix, index := range counters {
			if index > merged[prefix] {
				merged[prefix] = index
			}
		}
	}
	return merged, nil
}

func taskResultPatchIsNewer(node map[string]any, patch map[string]json.RawMessage) bool {
	rules := capability.TaskRules()
	raw, ok := patch[rules.TimestampPath]
	if !ok || string(raw) == "null" {
		return false
	}
	incoming, err := parseTimestampValue(raw)
	if err != nil {
		return false
	}
	current, exists := canvasPathValue(node, rules.TimestampPath)
	if !exists {
		return true
	}
	stored, err := parseTimestampValue(jsonRawValue(current))
	return err == nil && incoming.After(stored)
}

func parseTimestampValue(raw json.RawMessage) (time.Time, error) {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil || strings.TrimSpace(text) == "" {
		return time.Time{}, fmt.Errorf("任务更新时间无效")
	}
	return time.Parse(time.RFC3339Nano, text)
}

// isTaskResultPath 是 capability.TaskContract 在写核侧的读取口，判断范围
// （metadata 前缀 + task 前缀 + 结果 key）全部来自声明。
func isTaskResultPath(path string) bool {
	return capability.TaskRules().IsResultPath(path)
}
