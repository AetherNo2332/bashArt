package application

import "reflect"

type creationCanvasDiff struct {
	baselineNodes                          map[string]map[string]any
	oldNodes, newNodes, oldEdges, newEdges map[string]map[string]any
	add, edges                             map[string]creationCanvasOp
	updates                                map[string][]creationCanvasOp
	approved                               map[string]bool
}

func validateCreationDocumentFields(before, after map[string]any) error {
	for key, value := range before {
		if key == "nodes" || key == "connections" || key == "updatedAt" {
			continue
		}
		if !reflect.DeepEqual(value, after[key]) {
			return creationConflict("画布提交修改了方案外内容")
		}
	}
	for key := range after {
		if _, ok := before[key]; !ok && key != "updatedAt" {
			return creationConflict("画布提交包含方案外字段")
		}
	}
	return nil
}
func (d *creationCanvasDiff) readObjects(before, after map[string]any) (err error) {
	d.oldNodes, err = creationObjects(before["nodes"])
	if err != nil {
		return err
	}
	d.newNodes, err = creationObjects(after["nodes"])
	if err != nil {
		return err
	}
	d.oldEdges, err = creationObjects(before["connections"])
	if err != nil {
		return err
	}
	d.newEdges, err = creationObjects(after["connections"])
	return err
}
func (d *creationCanvasDiff) indexOperations(ops []creationCanvasOp) {
	d.add = map[string]creationCanvasOp{}
	d.updates = map[string][]creationCanvasOp{}
	d.edges = map[string]creationCanvasOp{}
	d.approved = map[string]bool{}
	for _, op := range ops {
		switch op.Type {
		case "add_node":
			d.add[op.ID] = op
			d.approved[op.ID] = true
		case "update_node":
			d.updates[op.ID] = append(d.updates[op.ID], op)
			d.approved[op.ID] = true
		case "connect_nodes":
			d.edges[op.ID] = op
		}
	}
}
func (d *creationCanvasDiff) validateExistingNode(repo RunTx, userID, runID, id string, old map[string]any) error {
	next := d.newNodes[id]
	if next == nil {
		return creationConflict("不允许删除已有节点")
	}
	if reflect.DeepEqual(old, next) {
		return nil
	}
	expected := mergeCreationMaps(old, nil)
	metadata, _ := old["metadata"].(map[string]any)
	metadata = mergeCreationMaps(metadata, nil)
	for _, op := range d.updates[id] {
		if baseline := d.baselineNodes[id]; baseline != nil {
			if err := validateCreationManualEdits(old, metadata, baseline, op); err != nil {
				return err
			}
		}
		for key, value := range op.Patch {
			if key == "metadata" {
				m, _ := value.(map[string]any)
				metadata = mergeCreationMaps(metadata, m)
			} else {
				expected[key] = value
			}
		}
		metadata = mergeCreationMaps(metadata, op.Metadata)
	}
	expected["metadata"] = metadata
	if reflect.DeepEqual(expected, next) {
		return nil
	}
	if !d.approved[id] {
		return creationConflict("不能修改方案外节点")
	}
	actualMeta, _ := next["metadata"].(map[string]any)
	withoutMeta := mergeCreationMaps(next, nil)
	withoutMeta["metadata"] = metadata
	if !reflect.DeepEqual(expected, withoutMeta) {
		return creationConflict("节点字段超出批准范围")
	}
	if err := validateCreationResultMetadata(repo, userID, runID, id, metadata, actualMeta); err != nil {
		return err
	}
	return nil
}
func validateCreationManualEdits(old, metadata, baseline map[string]any, op creationCanvasOp) error {
	for key, want := range op.Patch {
		if key == "metadata" {
			continue
		}
		if !reflect.DeepEqual(old[key], baseline[key]) && !reflect.DeepEqual(old[key], want) {
			return creationConflict("节点已被手工编辑，请重新确认修改范围")
		}
	}
	baselineMeta, _ := baseline["metadata"].(map[string]any)
	patchMeta, _ := op.Patch["metadata"].(map[string]any)
	for key, want := range mergeCreationMaps(patchMeta, op.Metadata) {
		if !reflect.DeepEqual(metadata[key], baselineMeta[key]) && !reflect.DeepEqual(metadata[key], want) {
			return creationConflict("节点内容已被手工编辑，请重新确认")
		}
	}
	return nil
}
func (d *creationCanvasDiff) validateAddedNodes() error {
	for id, node := range d.newNodes {
		if d.oldNodes[id] != nil {
			continue
		}
		op, ok := d.add[id]
		if !ok {
			return creationConflict("节点未获方案批准")
		}
		expected := creationAddedNode(op)
		if !reflect.DeepEqual(expected, node) {
			return creationConflict("新增节点参数与批准方案不同")
		}
	}
	return nil
}
func (d *creationCanvasDiff) validateEdges() error {
	for id, edge := range d.oldEdges {
		if !reflect.DeepEqual(edge, d.newEdges[id]) {
			return creationConflict("不允许修改或删除已有连线")
		}
	}
	for id, edge := range d.newEdges {
		if d.oldEdges[id] != nil {
			continue
		}
		op, ok := d.edges[id]
		if !ok {
			return creationConflict("连线未获批准")
		}
		expected := map[string]any{"id": id, "fromNodeId": op.FromNodeID, "toNodeId": op.ToNodeID}
		if op.FromHandleID != "" {
			expected["fromHandleId"] = op.FromHandleID
		}
		if op.ToHandleID != "" {
			expected["toHandleId"] = op.ToHandleID
		}
		if !reflect.DeepEqual(expected, edge) || d.newNodes[op.FromNodeID] == nil || d.newNodes[op.ToNodeID] == nil {
			return creationConflict("连线参数与批准范围不同")
		}
	}
	return nil
}
