package storyboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/storyboard"
)

type Asset struct {
	Ref  string `json:"ref"`
	Role string `json:"role"`
}

// Provider call IDs may repeat in another model step. Resolve service-owned
// identities before approval so replay and apply use the same durable identity.

func AssetsSchema() map[string]any {
	return map[string]any{"type": "array", "maxItems": 100, "items": map[string]any{
		"type": "object", "properties": map[string]any{
			"ref":  map[string]any{"type": "string", "minLength": 1, "description": "当前画布节点 ID 或唯一的完整名称；同名多版本必须使用读取结果中的 ID"},
			"role": map[string]any{"type": "string", "enum": []string{"character", "environment", "wardrobe", "prop", "weapon", "style", "motion", "audio"}},
		}, "required": []string{"ref", "role"}, "additionalProperties": false,
	}}
}

func (a *Adapter) ResolveBusinessReferences(doc map[string]any, refs []string) ([]string, error) {
	if len(refs) > 100 {
		return nil, kernel.BadAuthRequest("资产引用最多100项")
	}
	result := make([]string, 0, len(refs))
	seen := map[string]bool{}
	for _, ref := range refs {
		if strings.TrimSpace(ref) == "" {
			return nil, a.host.FieldError("ref", "invalid_reference", "资产引用不能为空")
		}
		matches := []string{}
		for _, node := range mapsOf(doc["nodes"]) {
			if nodeUsageStatus(node) == "archived" {
				continue
			}
			id, title := kernel.StringValue(node["id"]), kernel.StringValue(node["title"])
			if id == ref {
				matches = []string{id}
				break
			}
			meta := nodeMetadata(node)
			if title == ref || kernel.StringValue(meta["characterName"]) == ref {
				matches = append(matches, id)
			}
		}
		if len(matches) == 0 {
			return nil, a.host.FieldError("ref", "reference_missing", "找不到可用资产「"+kernel.TruncateRunes(ref, 120)+"」，请先搜索画布并选择实际节点")
		}
		if len(matches) != 1 {
			sort.Strings(matches)
			return nil, a.host.FieldError("ref", "reference_ambiguous", "资产「"+kernel.TruncateRunes(ref, 120)+"」存在多个版本或同名节点，请明确选择节点 ID："+strings.Join(matches, "、"))
		}
		if !seen[matches[0]] {
			result = append(result, matches[0])
			seen[matches[0]] = true
		}
	}
	return result, nil
}

func (a *Adapter) NormalizePatch(doc, patch map[string]any) (map[string]any, error) {
	result := map[string]any{}
	for key, value := range patch {
		result[key] = value
	}
	if raw, exists := result["assets"]; exists {
		if _, conflict := result["assetBindings"]; conflict {
			return nil, kernel.BadAuthRequest("assets 与底层 assetBindings 不能同时提交")
		}
		if raw == nil {
			return nil, kernel.BadAuthRequest("assets 必须是数组；清空资产使用 []")
		}
		encoded, err := json.Marshal(raw)
		if err != nil {
			return nil, err
		}
		var assets []Asset
		if err := json.Unmarshal(encoded, &assets); err != nil || len(assets) > 100 {
			return nil, kernel.BadAuthRequest("assets 必须是最多100项的资产引用数组")
		}
		bindings := []any{}
		seen := map[string]bool{}
		for _, asset := range assets {
			ids, err := a.ResolveBusinessReferences(doc, []string{asset.Ref})
			if err != nil {
				return nil, err
			}
			if seen[ids[0]] {
				return nil, kernel.BadAuthRequest("同一镜头资产不能重复，请为每项资产选择一个用途")
			}
			seen[ids[0]] = true
			priority := map[string]int{"character": 100, "environment": 90, "wardrobe": 80, "prop": 80, "weapon": 80, "style": 60, "motion": 70, "audio": 70}[asset.Role]
			if priority == 0 {
				return nil, kernel.BadAuthRequest("资产用途无效")
			}
			bindings = append(bindings, map[string]any{"nodeId": ids[0], "role": asset.Role, "priority": float64(priority)})
		}
		delete(result, "assets")
		result["assetBindings"] = bindings
		// Both legacy characters and assetBindings feed generation. Replacing the
		// declared cast must not silently retain a second, stale character list.
		result["characters"] = []any{}
	}
	if err := capability.ValidateEditableFields(capability.StoryboardRowFields(), result); err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	if err := ValidateReferences(doc, result); err != nil {
		return nil, err
	}
	return result, nil
}

// Plan on a copy so one invalid target or reference cannot partially mutate a batch.
func (a *Adapter) PlanRows(doc map[string]any, rows []map[string]any, args EditArgs, userID, callID string) ([]map[string]any, []string, error) {
	if err := CheckRowEditArgs(args); err != nil {
		return nil, nil, err
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return nil, nil, err
	}
	next := []map[string]any{}
	if err := json.Unmarshal(raw, &next); err != nil {
		return nil, nil, err
	}
	if args.Action == "write_rows" {
		return a.PlanDirectWrite(doc, next, args, userID, callID)
	}
	if args.Action == "batch_update" || args.Action == "append_rows" {
		return a.PlanBatch(doc, next, args, userID, callID)
	}
	if args.Updates != nil || args.Rows != nil {
		return nil, nil, kernel.BadAuthRequest("当前操作不接受 updates 或 rows")
	}
	selected, err := a.EditSelection(next, args)
	if err != nil {
		return nil, nil, err
	}
	patch := args.Patch
	if args.Action == "set_assets" {
		if len(patch) > 0 || args.Assets == nil {
			return nil, nil, kernel.BadAuthRequest("set_assets 需要 assets，不接受 patch；[] 表示清空")
		}
		patch = map[string]any{"assets": args.Assets}
	}
	var fields []string
	if AssetAction(args.Action) && args.Action != "set_assets" {
		fields, err = a.PlanAssetDelta(doc, next, args, selected)
	} else if args.Action == "remove" {
		next, fields, err = PlanRemove(next, patch, selected)
	} else {
		next, fields, err = a.PlanPatch(doc, next, patch, args, selected, userID, callID)
	}
	if err != nil {
		return nil, nil, err
	}
	for index, row := range next {
		row["shotNumber"] = float64(index + 1)
	}
	return next, fields, nil
}

// CheckRowEditArgs rejects unknown actions and arguments
// that belong to other storyboard actions.
func CheckRowEditArgs(args EditArgs) error {
	if args.Action != "write_rows" && args.Action != "append" && args.Action != "append_rows" && args.Action != "batch_update" && args.Action != "update" && args.Action != "remove" && !AssetAction(args.Action) {
		return kernel.BadAuthRequest("不支持的镜头编辑操作")
	}
	if args.References != nil || args.ReferenceNodeIDs != nil || args.OutputMode != "" || args.OutputNodeID != "" || (!AssetAction(args.Action) && args.Assets != nil) {
		return kernel.BadAuthRequest("镜头编辑包含不适用于当前操作的参数")
	}
	return nil
}

func (a *Adapter) PlanDirectWrite(doc map[string]any, rows []map[string]any, args EditArgs, userID, callID string) ([]map[string]any, []string, error) {
	if err := ValidateDirectWriteArgs(args); err != nil {
		return nil, nil, err
	}
	fields := []string{}
	if len(args.RemoveRowIDs) > 0 {
		start := len(rows) - len(args.RemoveRowIDs)
		if start < 0 {
			return nil, nil, kernel.BadAuthRequest("只能删除现有分镜末尾行")
		}
		for index, row := range rows[start:] {
			id := kernel.StringValue(row["id"])
			if id != args.RemoveRowIDs[index] || storyboard.RowLocked(row) || storyboard.RowLoading(row) || storyboard.RowHasBindings(doc, args.NodeID, row) {
				return nil, nil, a.host.FieldError("removeRowIds", "protected_rows", "仅可按原顺序删除未锁定、无素材或产物关联的末尾镜头；整批未执行")
			}
		}
		rows = rows[:start]
		fields = append(fields, "镜头行")
	}
	lockedRows := storyboard.LockedRows(rows)
	if err := a.ValidateDirectUpdates(args.Updates, lockedRows); err != nil {
		return nil, nil, err
	}
	if len(args.Updates) > 0 {
		var changed []string
		var err error
		rows, changed, err = a.PlanBatch(doc, rows, EditArgs{Action: "batch_update", Updates: args.Updates}, userID, callID)
		if err != nil {
			return nil, nil, err
		}
		fields = append(fields, changed...)
	}
	if len(args.NewRows) > 0 {
		var changed []string
		var err error
		rows, changed, err = a.PlanBatch(doc, rows, EditArgs{Action: "append_rows", NodeID: args.NodeID, Rows: args.NewRows}, userID, callID)
		if err != nil {
			return nil, nil, err
		}
		fields = append(fields, changed...)
	}
	return rows, fields, nil
}

func ValidateDirectWriteArgs(args EditArgs) error {
	if args.OperationID == "" || len(args.Updates)+len(args.NewRows)+len(args.RemoveRowIDs) == 0 {
		return kernel.BadAuthRequest("write_rows 需要 operationId 和至少一项镜头变更")
	}
	if args.RowID != "" || args.RowIDs != nil || args.Patch != nil || args.Rows != nil {
		return kernel.BadAuthRequest("write_rows 使用 updates、newRows 或 removeRowIds")
	}
	return nil
}

func (a *Adapter) ValidateDirectUpdates(updates []RowUpdate, lockedRows map[string]bool) error {
	rows := make([]storyboard.RowUpdate, 0, len(updates))
	for _, update := range updates {
		rows = append(rows, storyboard.RowUpdate{RowID: update.RowID, Patch: update.Patch})
	}
	return a.RuleError(storyboard.ValidateDirectUpdates(rows, lockedRows, storyboard.DirectWriteManagedFields))
}

// RuleError converts domain field rejections into the app
// tool field error.
func (a *Adapter) RuleError(err error) error {
	var field *storyboard.FieldError
	if errors.As(err, &field) {
		return a.host.FieldError(field.Field, field.Reason, field.Message)
	}
	return err
}

// EditSelection resolves rowId/rowIds, checks the selection
// size for the action and rejects locked rows unless the edit only unlocks.
func (a *Adapter) EditSelection(next []map[string]any, args EditArgs) (map[string]bool, error) {
	ids := append([]string(nil), args.RowIDs...)
	if args.RowID != "" {
		if len(ids) > 0 {
			return nil, kernel.BadAuthRequest("rowId 与 rowIds 只能选择一种")
		}
		ids = []string{args.RowID}
	}
	if args.Action == "append" {
		if len(ids) > 0 || len(next) >= MaxRows {
			return nil, kernel.BadAuthRequest("追加镜头不能指定已有行，分镜最多100行")
		}
	} else if len(ids) == 0 || len(ids) > 100 {
		return nil, kernel.BadAuthRequest("请选择1到100个真实分镜行 ID")
	}
	selectionField := "rowIds"
	if args.RowID != "" {
		selectionField = "rowId"
	}
	if err := a.ValidateRowIDs(next, ids, selectionField); err != nil {
		return nil, err
	}
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	for _, row := range next {
		if !selected[kernel.StringValue(row["id"])] || row["locked"] != true {
			continue
		}
		unlockOnly := args.Action == "update" && len(args.Patch) == 1 && args.Patch["locked"] == false
		if !unlockOnly {
			return nil, kernel.BadAuthRequest(fmt.Sprintf("镜头 %v 已锁定，请先请用户解锁或跳过", row["shotNumber"]))
		}
	}
	return selected, nil
}

// PlanAssetDelta applies add/remove/upsert asset deltas to
// the selected rows.
func (a *Adapter) PlanAssetDelta(doc map[string]any, next []map[string]any, args EditArgs, selected map[string]bool) ([]string, error) {
	if len(args.Patch) > 0 || len(args.Assets) == 0 {
		return nil, kernel.BadAuthRequest("增量资产操作需要非空 assets，不接受 patch")
	}
	normalized, err := a.NormalizePatch(doc, map[string]any{"assets": args.Assets})
	if err != nil {
		return nil, err
	}
	for _, row := range next {
		if selected[kernel.StringValue(row["id"])] {
			if err := a.AssetDelta(doc, row, mapsOf(normalized["assetBindings"]), args.Action); err != nil {
				return nil, err
			}
		}
	}
	return []string{"assetBindings", "characters"}, nil
}

// PlanRemove drops the selected rows; rows still generating
// cannot be removed.
func PlanRemove(next []map[string]any, patch map[string]any, selected map[string]bool) ([]map[string]any, []string, error) {
	if len(patch) > 0 {
		return nil, nil, kernel.BadAuthRequest("删除镜头不接受 patch")
	}
	if err := storyboard.ValidateSelectedRemoval(next, selected); err != nil {
		return nil, nil, kernel.BadAuthRequest("镜头正在生成，不能删除；请先等待任务结束")
	}
	retained := []map[string]any{}
	for _, row := range next {
		if !selected[kernel.StringValue(row["id"])] {
			retained = append(retained, row)
		}
	}
	return retained, []string{"镜头行"}, nil
}

// PlanPatch normalizes the patch, then appends a new row or
// patches the selected rows (set_assets arrives here as an assets patch).
func (a *Adapter) PlanPatch(doc map[string]any, next []map[string]any, patch map[string]any, args EditArgs, selected map[string]bool, userID, callID string) ([]map[string]any, []string, error) {
	if len(patch) == 0 {
		return nil, nil, kernel.BadAuthRequest("镜头编辑需要 patch")
	}
	normalized, err := a.NormalizePatch(doc, patch)
	if err != nil {
		return nil, nil, err
	}
	fields := []string{}
	for key := range normalized {
		fields = append(fields, key)
	}
	sort.Strings(fields)
	if args.Action == "append" {
		if err := ValidateRow(normalized, true); err != nil {
			return nil, nil, err
		}
		row := RowDefaults()
		for key, value := range normalized {
			row[key] = value
		}
		row["id"] = AppendRowID(userID, args.NodeID, callID, next)
		return append(next, row), fields, nil
	}
	for _, row := range next {
		if !selected[kernel.StringValue(row["id"])] {
			continue
		}
		if err := ApplyRowPatch(row, normalized); err != nil {
			return nil, nil, err
		}
	}
	return next, fields, nil
}

func ApplyRowPatch(row, patch map[string]any) error {
	for key, value := range patch {
		row[key] = value
	}
	// Persisted IDs, output ownership and legacy metadata are not editable fields.
	creative := map[string]any{"durationSeconds": row["durationSeconds"], "plotDescription": kernel.StringValue(row["plotDescription"]), "videoMotionPrompt": kernel.StringValue(row["videoMotionPrompt"])}
	if err := ValidateRow(creative, true); err != nil {
		return err
	}
	return ValidateSourceRange(row)
}

func (a *Adapter) PlanBatch(doc map[string]any, rows []map[string]any, args EditArgs, userID, callID string) ([]map[string]any, []string, error) {
	if args.RowID != "" || args.RowIDs != nil || args.Patch != nil {
		return nil, nil, kernel.BadAuthRequest("批量操作不接受 rowId、rowIds 或 patch；请使用 updates 或 rows")
	}
	count, _, err := a.BatchCount(args, len(rows))
	if err != nil {
		return nil, nil, err
	}
	if args.Action == "batch_update" {
		if err := a.ValidateBatchIDs(rows, args.Updates, count); err != nil {
			return nil, nil, err
		}
	}
	byID := map[string]map[string]any{}
	for _, row := range rows {
		byID[kernel.StringValue(row["id"])] = row
	}
	fields := map[string]bool{}
	for i := 0; i < count; i++ {
		path := fmt.Sprintf("rows[%d]", i)
		var input map[string]any
		if args.Action == "batch_update" {
			input = args.Updates[i].Patch
			path = fmt.Sprintf("updates[%d].patch", i)
		} else {
			input = args.Rows[i]
		}
		normalized, err := a.NormalizePatch(doc, input)
		if err != nil {
			return nil, nil, a.host.FieldError(path, "invalid_row", path+" 无效："+err.Error()+"；整批未执行")
		}
		if args.Action == "append_rows" {
			err = ValidateRow(normalized, true)
			if err == nil {
				row := RowDefaults()
				for key, value := range normalized {
					row[key] = value
				}
				row["id"] = AppendRowID(userID, args.NodeID, callID, rows)
				row["shotNumber"] = float64(len(rows) + 1)
				rows = append(rows, row)
			}
		} else {
			err = ApplyRowPatch(byID[args.Updates[i].RowID], normalized)
		}
		if err != nil {
			return nil, nil, a.host.FieldError(path, "invalid_row", path+" 无效："+err.Error()+"；整批未执行")
		}
		for name := range normalized {
			fields[name] = true
		}
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	return rows, names, nil
}

// BatchCount 校验批量规模：append_rows 用 rows、batch_update 用
// updates，两者都限制在 1 到 100 项；追加时还要计入现有行数。
func (a *Adapter) BatchCount(args EditArgs, existing int) (int, string, error) {
	count, field := len(args.Updates), "updates"
	if args.Action == "append_rows" {
		count, field = len(args.Rows), "rows"
		if args.Updates != nil {
			return 0, "", kernel.BadAuthRequest("append_rows 不接受 updates")
		}
		if existing+count > MaxRows {
			return 0, "", a.host.FieldError("rows", "item_count", "rows 追加后分镜最多100行；整批未执行")
		}
	} else if args.Rows != nil {
		return 0, "", kernel.BadAuthRequest("batch_update 不接受 rows")
	}
	if count < 1 || count > MaxRows {
		return 0, "", a.host.FieldError(field, "item_count", field+" 必须包含1到100项；整批未执行")
	}
	return count, field, nil
}

// ValidateBatchIDs 校验 batch_update 的 rowId 全部存在且不重复；
// 错误定位到第一个坏下标，整批不执行。
func (a *Adapter) ValidateBatchIDs(rows []map[string]any, updates []RowUpdate, count int) error {
	ids := make([]string, count)
	known, seen := map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		known[kernel.StringValue(row["id"])] = true
	}
	badIndex := -1
	for i, update := range updates {
		ids[i] = update.RowID
		if badIndex < 0 && (!known[update.RowID] || seen[update.RowID]) {
			badIndex = i
		}
		seen[update.RowID] = true
	}
	if err := a.ValidateRowIDs(rows, ids, "updates"); err != nil {
		path := fmt.Sprintf("updates[%d].rowId", badIndex)
		if typed, ok := err.(*RowIDError); ok {
			typed.Cause = a.host.FieldError(path, "invalid_row_ids", path+" 不存在或重复；使用最新读取的 rowId；整批未执行")
		}
		return err
	}
	return nil
}

func AppendRowID(userID, nodeID, mutationID string, rows []map[string]any) string {
	seed := fmt.Sprintf("storyboard:%s:%s:%d", nodeID, mutationID, len(rows)+1)
	used := make(map[string]bool, len(rows))
	for _, row := range rows {
		used[kernel.StringValue(row["id"])] = true
	}
	for attempt := 0; ; attempt++ {
		candidateSeed := seed
		if attempt > 0 {
			candidateSeed = fmt.Sprintf("%s:collision:%d", seed, attempt)
		}
		id := deterministicID(userID, candidateSeed)
		if !used[id] {
			return id
		}
	}
}
