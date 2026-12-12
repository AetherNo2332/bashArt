package runops

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	agentruntime "yingce/backend/internal/agent/runtime"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/canvas/storyboard"
	"yingce/backend/internal/kernel"
)

func storyboardArguments(call canvasruntime.Call) (map[string]any, string, error) {
	var fields map[string]any
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &fields); err != nil {
		return nil, "", agentruntime.JSONArgumentError(err)
	}
	action := stringValue(fields["action"])
	if stringValue(fields["nodeId"]) == "" {
		return nil, action, storyboardFieldError("nodeId", "required", "分镜工具需要 nodeId")
	}
	return fields, action, nil
}
func storyboardCallFields(call canvasruntime.Call, fields map[string]any, keys ...string) canvasruntime.Call {
	subset := map[string]any{}
	for _, key := range keys {
		if value, exists := fields[key]; exists {
			subset[key] = value
		}
	}
	raw, _ := json.Marshal(subset)
	call.Function.Arguments = string(raw)
	return call
}
func storyboardWriteRowIDs(fields map[string]any, ids []string, action string) []string {
	for _, update := range creationMaps(fields["updates"]) {
		ids = append(ids, stringValue(update["rowId"]))
	}
	if action == "write_rows" {
		ids = append(ids, canvasruntime.CloudAgentStrings(fields["removeRowIds"])...)
	}
	return ids
}
func normalizedStoryboardWriteCall(call canvasruntime.Call, fields map[string]any, action string) (canvasruntime.Call, error) {
	internal := storyboardCallFields(call, fields, "operationId", "storyboardRevision", "snapshotHash", "nodeId", "rowId", "rowIds", "patch", "updates", "newRows", "removeRowIds", "assets", "references", "referenceNodeIds", "outputMode", "outputNodeId")
	var args map[string]any
	_ = json.Unmarshal([]byte(internal.Function.Arguments), &args)
	if action == "lock" || action == "unlock" {
		args["action"] = "update"
		args["patch"] = map[string]any{"locked": action == "lock"}
	} else if action == "update" && fields["updates"] != nil {
		args["action"] = "batch_update"
	} else {
		args["action"] = action
	}
	if action == "update" {
		patches := []map[string]any{}
		if patch, ok := fields["patch"].(map[string]any); ok {
			patches = append(patches, patch)
		}
		for _, update := range creationMaps(fields["updates"]) {
			if patch, ok := update["patch"].(map[string]any); ok {
				patches = append(patches, patch)
			}
		}
		for _, patch := range patches {
			for key := range patch {
				if key == "locked" || key == "mediaReview" {
					return call, storyboardFieldError("patch."+key, "managed_field", "锁定请用 lock/unlock；媒体复核标记由画布管理")
				}
			}
		}
	}
	raw, _ := json.Marshal(args)
	internal.Function.Arguments = string(raw)
	return internal, nil
}
func cloudAgentStoryboardMarkdown(result map[string]any) string {
	board, _ := result["storyboard"].(map[string]any)
	rows := creationMaps(board["rows"])
	lines := []string{"| 镜头 | rowId | 时长 | 景别 | 画面 | 台词 | 角色 | 锁定 | 待复核 |", "|---:|---|---:|---|---|---|---|---|---|"}
	cell := func(value any) string {
		if value == nil {
			return ""
		}
		text := fmt.Sprint(value)
		text = strings.ReplaceAll(text, "\r", "")
		text = strings.ReplaceAll(text, "\n", "<br>")
		return strings.ReplaceAll(text, "|", "\\|")
	}
	for _, row := range rows {
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s | %s | %s |", cell(row["shotNumber"]), cell(row["rowId"]), cell(row["durationSeconds"]), cell(row["shotSize"]), cell(row["plotDescription"]), cell(row["dialogue"]), cell(row["characters"]), cell(row["locked"]), cell(row["mediaReview"])))
	}
	return strings.Join(lines, "\n")
}

func StoryboardArguments(call canvasruntime.Call) (json.RawMessage, string, error) {
	fields, action, err := storyboardArguments(call)
	if err != nil {
		return nil, action, err
	}
	raw, err := json.Marshal(fields)
	return raw, action, err
}
func StoryboardCallFields(call canvasruntime.Call, raw json.RawMessage, keys ...string) (canvasruntime.Call, error) {
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return call, err
	}
	return storyboardCallFields(call, fields, keys...), nil
}
func NormalizeStoryboardWrite(call canvasruntime.Call, raw json.RawMessage, action string) (canvasruntime.Call, error) {
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return call, err
	}
	return normalizedStoryboardWriteCall(call, fields, action)
}
func StoryboardMarkdown(raw json.RawMessage) (string, error) {
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", err
	}
	return cloudAgentStoryboardMarkdown(result), nil
}

func storyboardFieldError(field, issue, message string) error {
	return canvasruntime.NewFieldArgumentError(canvasruntime.NewArgumentError(kernel.BadAuthRequest(message)), field, issue)
}

func prepareStoryboardWrite(call canvasruntime.Call, fields map[string]any, action string, doc map[string]any) (canvasruntime.Call, error) {
	switch action {
	case "write_rows", "update", "lock", "unlock", "set_assets", "add_assets", "remove_assets", "upsert_assets", "set_references", "add_references", "remove_references", "bind_output", "unbind_output":
	default:
		return call, storyboardFieldError("action", "invalid_value", "未知分镜 action；请先读取工具合同")
	}
	_, _, rows, err := storyboardagent.NodeFromDocument(doc, stringValue(fields["nodeId"]))
	if err != nil {
		return call, err
	}
	ids := canvasruntime.CloudAgentStrings(fields["rowIds"])
	if id := stringValue(fields["rowId"]); id != "" {
		ids = append(ids, id)
	}
	ids = storyboardWriteRowIDs(fields, ids, action)
	if storyboardagent.SharedAction(action) {
		ids = nil
		for _, row := range rows {
			ids = append(ids, stringValue(row["id"]))
		}
	} else if len(ids) == 0 && action != "write_rows" {
		return call, storyboardFieldError("rowIds", "required", "请指定要修改的真实镜头 ID")
	}
	if !storyboardagent.SharedAction(action) && len(ids) > 0 {
		if err := validateStoryboardRowIDs(rows, ids, "rowIds"); err != nil {
			return call, err
		}
	}
	for _, row := range rows {
		if row["locked"] == true && action != "unlock" && slices.Contains(ids, stringValue(row["id"])) {
			return call, storyboardFieldError("rowIds", "locked", fmt.Sprintf("镜头 %v 已锁定，请先请用户解锁或跳过", row["shotNumber"]))
		}
	}
	return normalizedStoryboardWriteCall(call, fields, action)
}
func PrepareStoryboardWrite(call canvasruntime.Call, fields, document json.RawMessage, action string) (canvasruntime.Call, error) {
	var args, doc map[string]any
	if err := json.Unmarshal(fields, &args); err != nil {
		return call, err
	}
	if err := json.Unmarshal(document, &doc); err != nil {
		return call, err
	}
	if args == nil || doc == nil {
		return call, ErrUnavailable
	}
	return prepareStoryboardWrite(call, args, action, doc)
}

func validateStoryboardRowIDs(rows []map[string]any, ids []string, field string) error {
	err := storyboard.ValidateRowIDs(rows, ids)
	if err == nil {
		return nil
	}
	var invalid *storyboard.RowIDError
	if !errors.As(err, &invalid) {
		return err
	}
	return &storyboardagent.RowIDError{Cause: storyboardFieldError(field, "invalid_row_ids", "分镜行不存在或重复；按 invalidRowIds/duplicateRowIds 修正，使用最新读取的 rowId；整批未执行"), InvalidRowIDs: invalid.Invalid, DuplicateRowIDs: invalid.Duplicate}
}
