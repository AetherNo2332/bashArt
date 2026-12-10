package canvas

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// applyCanvasSetField keeps whole-value CAS for every field except idCounters.
// idCounters is a per-prefix high water: a replay or a stale baseline must not
// hand out a number that has already been issued, so all three snapshots merge.
func applyCanvasSetField(payload map[string]json.RawMessage, field string, value, beforeValue json.RawMessage, current any, exists bool) error {
	if field != "idCounters" {
		if !canvasExpectedValueMatches(current, exists, beforeValue) && !canvasExpectedValueMatches(current, exists, value) {
			return canvasOperationConflict("画布字段 %q 已被其他写入修改", field)
		}
		writeCanvasField(payload, field, value)
		return nil
	}
	merged, err := mergeCanvasIDCounters(payload[field], beforeValue, value)
	if err != nil {
		return err
	}
	payload[field] = jsonRawValue(merged)
	return nil
}

func writeCanvasField(payload map[string]json.RawMessage, field string, value json.RawMessage) {
	if string(value) == "null" {
		delete(payload, field)
		return
	}
	payload[field] = append(json.RawMessage(nil), value...)
}

// mergeCanvasIDCounters takes max per prefix across all snapshots.
// Malformed objects/numbers are rejected instead of silently dropping counters;
// null, empty objects and absent prefixes contribute nothing.
func mergeCanvasIDCounters(snapshots ...json.RawMessage) (map[string]int64, error) {
	merged := map[string]int64{}
	for _, raw := range snapshots {
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var counters map[string]int64
		if err := json.Unmarshal(raw, &counters); err != nil {
			return nil, fmt.Errorf("idCounters 格式无效: %w", err)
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
	raw, ok := patch["metadata.taskUpdatedAt"]
	if !ok || string(raw) == "null" {
		return false
	}
	incoming, err := parseTaskTimestamp(raw)
	if err != nil {
		return false
	}
	current, exists := canvasPathValue(node, "metadata.taskUpdatedAt")
	if !exists {
		return true
	}
	stored, err := parseTaskTimestamp(jsonRawValue(current))
	return err == nil && incoming.After(stored)
}

func parseTaskTimestamp(raw json.RawMessage) (time.Time, error) {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil || strings.TrimSpace(text) == "" {
		return time.Time{}, fmt.Errorf("任务更新时间无效")
	}
	return time.Parse(time.RFC3339Nano, text)
}

// isTaskResultPath mirrors web canvas-sync-rebase.ts:86: task* keys plus the
// result payload keys follow the newest taskUpdatedAt.
func isTaskResultPath(path string) bool {
	key, ok := strings.CutPrefix(path, "metadata.")
	if !ok {
		return false
	}
	if strings.HasPrefix(key, "task") {
		return true
	}
	switch key {
	case "status", "content", "storageKey", "assetId", "richText":
		return true
	}
	return false
}
