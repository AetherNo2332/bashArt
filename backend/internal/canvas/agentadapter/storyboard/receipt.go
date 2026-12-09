package storyboard

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/canvas/storyboard"
)

// 回执按实际持久内容比较，避免单行编辑重复附送全表行标识。
func (a *Adapter) MutationReceipt(plan *MutationPlan, source CallSource) (map[string]any, error) {
	call := source.StoryboardCall()
	if len(plan.Preview.Items) == 0 {
		return nil, kernel.BadAuthRequest("分镜操作缺少目标节点")
	}
	nodeID := plan.Preview.Items[0].NodeID
	beforeDoc, err := documentMap(plan.BeforeJSON)
	if err != nil {
		return nil, err
	}
	_, board, rows, err := NodeFromDocument(plan.Document, nodeID)
	if err != nil {
		return nil, err
	}
	beforeBoard, beforeRows, err := BeforeState(beforeDoc, nodeID)
	if err != nil {
		return nil, err
	}
	changes, created, removed := storyboard.RowDiff(beforeRows, rows)
	affected, err := a.AffectedRows(call, len(created))
	if err != nil {
		return nil, err
	}
	snapshot := a.host.CanvasHash(plan.Document)
	summary := plan.Preview.Description
	if len(plan.Preview.Items) > 0 && strings.TrimSpace(plan.Preview.Items[0].Summary) != "" {
		summary = plan.Preview.Items[0].Summary
	}
	receipt := map[string]any{
		"canvasId": plan.Canvas.ID, "nodeId": nodeID, "snapshotHash": snapshot, "beforeSnapshotHash": plan.BeforeSnapshotHash,
		"applied": true, "changed": snapshot != plan.BeforeSnapshotHash, "affectedRows": affected, "changedRows": changes,
		"summary": summary, "preview": plan.Preview,
	}
	if len(created) > 0 {
		receipt["createdRows"] = created
	}
	if len(removed) > 0 {
		receipt["removedRowIds"] = removed
	}
	if fields := storyboard.ChangedFields(beforeBoard, board, "rows"); len(fields) > 0 {
		receipt["changedFields"] = fields
	}
	assets, err := a.AssetChanges(beforeDoc, plan.Document, nodeID, beforeRows, rows, stringIDs(board["referenceNodeIds"]))
	if err != nil {
		return nil, err
	}
	ReceiptAssets(receipt, assets, nodeID)
	if call.Name == "canvas_edit_storyboard" || call.Name == "storyboard" {
		var args EditArgs
		_ = json.Unmarshal([]byte(call.Arguments), &args)
		if SharedAction(args.Action) {
			receipt["referenceChanges"] = ReferenceChanges(beforeBoard, board, len(rows))
		}
	}
	return receipt, nil
}

// BeforeState reads the storyboard from the pre-edit
// document; a node created by this edit has an empty before state.
func BeforeState(beforeDoc map[string]any, nodeID string) (map[string]any, []map[string]any, error) {
	beforeBoard := map[string]any{}
	beforeRows := []map[string]any{}
	for _, node := range mapsOf(beforeDoc["nodes"]) {
		if kernel.StringValue(node["id"]) != nodeID {
			continue
		}
		var err error
		_, beforeBoard, beforeRows, err = NodeFromDocument(beforeDoc, nodeID)
		if err != nil {
			return nil, nil, err
		}
		break
	}
	return beforeBoard, beforeRows, nil
}

// AffectedRows counts the rows the call targeted (not the
// rows that changed): created rows for appends, updates for batches, else the
// selected row IDs.
func (a *Adapter) AffectedRows(source CallSource, createdCount int) (int, error) {
	call := source.StoryboardCall()
	if call.Name == "canvas_create_storyboard" {
		return createdCount, nil
	}
	var args EditArgs
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return 0, a.host.JSONArgumentError(err)
	}
	if args.Action == "update" && len(args.Updates) > 0 {
		args.Action = "batch_update"
	}
	switch args.Action {
	case "append", "append_rows":
		return createdCount, nil
	case "batch_update":
		return len(args.Updates), nil
	case "write_rows":
		return len(args.Updates) + len(args.RemoveRowIDs) + createdCount, nil
	}
	if args.RowID != "" {
		return 1, nil
	}
	return len(args.RowIDs), nil
}

// ReceiptAssets attaches asset changes and, when some row
// details were omitted, the read call that returns them.
func ReceiptAssets(receipt map[string]any, assets []any, nodeID string) {
	if len(assets) == 0 {
		return
	}
	receipt["assetChanges"] = assets
	remaining := []string{}
	for _, change := range mapsOf(assets) {
		if change["detailsOmitted"] == true {
			remaining = append(remaining, kernel.StringValue(change["rowId"]))
		}
	}
	if len(remaining) > 0 {
		receipt["assetChangesNextRead"] = map[string]any{"tool": "storyboard", "arguments": map[string]any{"action": "read", "nodeId": nodeID, "rowIds": remaining, "view": "bindings"}}
	}
}

func ReferenceChanges(beforeBoard, board map[string]any, rowCount int) map[string]any {
	old, next := stringIDs(beforeBoard["referenceNodeIds"]), stringIDs(board["referenceNodeIds"])
	added, removed, retained := []string{}, []string{}, []string{}
	for _, id := range old {
		if containsString(next, id) {
			retained = append(retained, id)
		} else {
			removed = append(removed, id)
		}
	}
	for _, id := range next {
		if !containsString(old, id) {
			added = append(added, id)
		}
	}
	return map[string]any{"scope": "shared", "addedNodeIds": added, "removedNodeIds": removed, "retainedNodeIds": retained, "affectedRows": rowCount}
}
