package canvasruntime

import (
	"encoding/json"
	"maps"
	"reflect"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/repository"
)

// Persist the delta in the same transaction as the canvas and run checkpoint.
// Clients can project it without fetching the entire canvas for every task.
func cloudAgentCanvasEventRecorder(runID string, state Context, record cloudAgentMutationRecorder) cloudAgentMutationRecorder {
	return func(repo *repository.Repository, input cloudAgentMutationInput) error {
		input.RunID = runID
		if err := record(repo, input); err != nil {
			return err
		}
		return emitCloudAgentCanvasChange(repo, runID, state, input)
	}
}

func cloudAgentKeyedObjectDiff(before, after any) []map[string]any {
	previous := map[string]map[string]any{}
	for _, item := range creationMaps(before) {
		previous[stringValue(item["id"])] = item
	}
	changes := []map[string]any{}
	for _, item := range creationMaps(after) {
		id := stringValue(item["id"])
		old := previous[id]
		if !reflect.DeepEqual(old, item) {
			changes = append(changes, map[string]any{"before": old, "after": item})
		}
		delete(previous, id)
	}
	for _, item := range creationMaps(before) {
		if previous[stringValue(item["id"])] != nil {
			changes = append(changes, map[string]any{"before": item, "after": nil})
		}
	}
	return changes
}

func emitCloudAgentCanvasChange(repo *repository.Repository, runID string, state Context, input cloudAgentMutationInput) error {
	before, err := creationDocument(input.BeforeJSON)
	if err != nil {
		return err
	}
	canvas, _, after, err := repo.CanvasDocumentMap(input.UserID, input.CanvasID)
	if err != nil {
		return err
	}
	return emitCloudAgentCanvasDocuments(runID, state, input, before, after, canvas.Revision)
}

func emitCloudAgentCanvasDocuments(runID string, state Context, input cloudAgentMutationInput, before, after map[string]any, revision int64) error {
	return emitCloudAgentCanvasChangeSet(runID, state, input, before, after, revision, commands.Diff(before, after), nil)
}

func emitCloudAgentCanvasChangeSet(runID string, state Context, input cloudAgentMutationInput, before, after map[string]any, revision int64, changes commands.ChangeSet, extras map[string]any) error {
	// Advance only over this run's own committed delta. A concurrent manual
	// edit makes the previous token differ and must still require a fresh read.
	if state.State.SnapshotHashes()["mediasnapshothash"] == cloudAgentMediaContentHash(before) {
		state.State.SnapshotHashes()["mediasnapshothash"] = cloudAgentMediaContentHash(after)
	}
	nodes := cloudAgentKeyedObjectDiff(before["nodes"], after["nodes"])
	edges := cloudAgentKeyedObjectDiff(before["connections"], after["connections"])
	previews := newCloudAgentCanvasPreviewIndex(input.Preview)
	actions := make([]map[string]any, 0, len(nodes)+len(edges))
	for _, change := range nodes {
		actions = append(actions, previews.nodeAction(change))
	}
	byID, err := creationObjects(after["nodes"])
	if err != nil {
		return err
	}
	actions = append(actions, cloudAgentCanvasEdgeActions(edges, byID)...)
	payload := map[string]any{
		"canvasId":  input.CanvasID,
		"operation": input.Operation,
		"revision":  revision,
		"actions":   actions,
		"changes":   changes,
	}
	if input.Preview != nil {
		payload["preview"] = input.Preview
		payload["text"] = input.Preview.Description
	}
	if state.HasCall || state.CallID != "" {
		payload["callId"] = state.CallID
	}
	maps.Copy(payload, extras)
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	state.State.Event(runID, "canvas_updated", raw)
	return nil
}

// cloudAgentCanvasPreviewIndex finds the approval preview item for a changed
// node: by operation and node first, else by node when only one item names it.
type cloudAgentCanvasPreviewIndex struct {
	byOperationAndNode map[string]cloudAgentApprovalPreviewItem
	byUniqueNode       map[string]cloudAgentApprovalPreviewItem
	ambiguousNode      map[string]bool
}

func newCloudAgentCanvasPreviewIndex(preview *cloudAgentApprovalPreview) cloudAgentCanvasPreviewIndex {
	index := cloudAgentCanvasPreviewIndex{byOperationAndNode: map[string]cloudAgentApprovalPreviewItem{}, byUniqueNode: map[string]cloudAgentApprovalPreviewItem{}, ambiguousNode: map[string]bool{}}
	if preview == nil {
		return index
	}
	for _, item := range preview.Items {
		if item.NodeID == "" {
			continue
		}
		index.byOperationAndNode[item.Operation+"\x00"+item.NodeID] = item
		if _, exists := index.byUniqueNode[item.NodeID]; exists {
			index.ambiguousNode[item.NodeID] = true
		} else {
			index.byUniqueNode[item.NodeID] = item
		}
	}
	return index
}

func (index cloudAgentCanvasPreviewIndex) find(operation, nodeID string) (cloudAgentApprovalPreviewItem, bool) {
	if item, ok := index.byOperationAndNode[operation+"\x00"+nodeID]; ok {
		return item, true
	}
	if !index.ambiguousNode[nodeID] {
		item, ok := index.byUniqueNode[nodeID]
		return item, ok
	}
	return cloudAgentApprovalPreviewItem{}, false
}

// nodeAction builds the human-readable change entry for one node, refined by
// its approval preview item when one matches.
func (index cloudAgentCanvasPreviewIndex) nodeAction(change map[string]any) map[string]any {
	node, _ := change["after"].(map[string]any)
	action := "updated"
	if node == nil {
		node, _ = change["before"].(map[string]any)
		action = "deleted"
	} else if old, _ := change["before"].(map[string]any); old == nil {
		action = "created"
	}
	entry := map[string]any{"action": action, "nodeId": node["id"], "title": node["title"], "nodeType": node["type"]}
	previewOperation := "update_node"
	if action == "created" {
		previewOperation = "add_node"
	} else if action == "deleted" {
		previewOperation = "delete_node"
	}
	if preview, ok := index.find(previewOperation, stringValue(node["id"])); ok {
		cloudAgentApplyPreviewToAction(entry, preview)
	}
	return entry
}

func cloudAgentApplyPreviewToAction(entry map[string]any, preview cloudAgentApprovalPreviewItem) {
	switch preview.Operation {
	case "duplicate_node":
		entry["action"] = "duplicated"
	case "set_parent":
		entry["action"] = "grouped"
	case "reorder_rows":
		entry["action"] = "reordered"
	case "replace_text":
		entry["action"] = "edited"
	}
	if preview.NodeTitle != "" {
		entry["title"] = preview.NodeTitle
	}
	if len(preview.Fields) > 0 {
		entry["fields"] = preview.Fields
	}
	if preview.ResultTitle != "" {
		entry["resultTitle"] = preview.ResultTitle
	}
	if preview.Summary != "" {
		entry["summary"] = preview.Summary
	}
}

// cloudAgentCanvasEdgeActions lists referenced/disconnected entries for edges
// whose source node still exists in the updated document.
func cloudAgentCanvasEdgeActions(edges []map[string]any, byID map[string]map[string]any) []map[string]any {
	actions := []map[string]any{}
	for _, change := range edges {
		edge, _ := change["after"].(map[string]any)
		edgeAction := "referenced"
		if edge == nil {
			edge, _ = change["before"].(map[string]any)
			edgeAction = "disconnected"
		}
		if node := byID[stringValue(edge["fromNodeId"])]; node != nil {
			entry := map[string]any{"action": edgeAction, "nodeId": node["id"], "title": node["title"], "nodeType": node["type"], "targetNodeId": edge["toNodeId"]}
			if target := byID[stringValue(edge["toNodeId"])]; target != nil {
				entry["targetTitle"], entry["targetNodeType"] = target["title"], target["type"]
			}
			// 连接不再由 Agent 操作产生，而是引用字段协调出来的派生结果：端点身份直接取
			// 变更后的文档，不再有 connect_nodes 预览可借。
			actions = append(actions, entry)
		}
	}
	return actions
}
