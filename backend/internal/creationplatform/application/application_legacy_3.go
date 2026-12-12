package application

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/canvas"
	capabilityregistry "yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type creationCanvasOp struct {
	Type         string         `json:"type"`
	ID           string         `json:"id,omitempty"`
	NodeType     string         `json:"nodeType,omitempty"`
	Title        string         `json:"title,omitempty"`
	Position     map[string]any `json:"position,omitempty"`
	X            *float64       `json:"x,omitempty"`
	Y            *float64       `json:"y,omitempty"`
	Width        *float64       `json:"width,omitempty"`
	Height       *float64       `json:"height,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	Patch        map[string]any `json:"patch,omitempty"`
	FromNodeID   string         `json:"fromNodeId,omitempty"`
	ToNodeID     string         `json:"toNodeId,omitempty"`
	FromHandleID string         `json:"fromHandleId,omitempty"`
	ToHandleID   string         `json:"toHandleId,omitempty"`
	IDs          []string       `json:"ids,omitempty"`
}

func validateCreationOps(ops []creationCanvasOp) error {
	if len(ops) == 0 || len(ops) > 100 {
		return kernel.BadAuthRequest("方案必须包含 1 到 100 项明确画布操作")
	}
	if err := validateCreationJSON(ops); err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, op := range ops {
		switch op.Type {
		case "add_node":
			if op.ID == "" || ids[op.ID] {
				return kernel.BadAuthRequest("新增节点必须使用不重复的稳定 ID")
			}
			ids[op.ID] = true
			if _, ok := capabilityregistry.BuiltinRegistry().Resolve(op.NodeType); !ok {
				return kernel.BadAuthRequest("该节点类型不在本期创作范围")
			}
		case "update_node":
			if op.ID == "" {
				return kernel.BadAuthRequest("更新节点缺少 ID")
			}
			for key := range op.Patch {
				switch key {
				case "title", "position", "width", "height", "metadata":
				default:
					return kernel.BadAuthRequest("方案包含不支持的节点更新字段")
				}
			}
		case "connect_nodes":
			if op.ID == "" || op.FromNodeID == "" || op.ToNodeID == "" {
				return kernel.BadAuthRequest("连线必须有稳定 ID 和两个端点")
			}
		case "select_nodes":
		default:
			return kernel.BadAuthRequest("创作方案仅允许新增、连线、更新和选择节点")
		}
	}
	return nil
}
func mergeCreationMaps(left, right map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range left {
		out[k] = v
	}
	for k, v := range right {
		out[k] = v
	}
	return out
}
func creationDocument(raw string) (map[string]any, error) {
	var doc map[string]any
	err := json.Unmarshal([]byte(raw), &doc)
	if doc == nil && err == nil {
		return nil, kernel.BadAuthRequest("画布文档格式无效")
	}
	return doc, err
}

func creationApprovalBaseline(raw string, ops []creationCanvasOp) (string, error) {
	doc, err := creationDocument(raw)
	if err != nil {
		return "", err
	}
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return "", err
	}
	selected := []any{}
	for _, op := range ops {
		if op.Type != "update_node" {
			continue
		}
		node := nodes[op.ID]
		if node == nil {
			return "", creationConflict("待修改节点不存在")
		}
		baseline := map[string]any{"id": op.ID}
		for key := range op.Patch {
			if key != "metadata" {
				baseline[key] = node[key]
			}
		}
		metadata, _ := node["metadata"].(map[string]any)
		patch, _ := op.Patch["metadata"].(map[string]any)
		saved := map[string]any{}
		for key := range mergeCreationMaps(patch, op.Metadata) {
			saved[key] = metadata[key]
		}
		baseline["metadata"] = saved
		selected = append(selected, baseline)
	}
	value := map[string]any{"nodes": selected}
	if err = validateCreationJSON(value); err != nil {
		return "", err
	}
	b, err := json.Marshal(value)
	return string(b), err
}
func (s *Application) creationCanvasSnapshot(userID, id string) (map[string]any, error) {
	run, err := s.store.CreationRun(userID, id)
	if err != nil {
		return nil, creationError(err)
	}
	_, _, doc, err := canvasDocument(s.store, userID, run.CanvasID)
	if err != nil {
		return nil, creationError(err)
	}
	return map[string]any{"document": doc, "snapshotHash": creationHash(doc)}, nil
}
func (s *Application) createRunCanvas(userID, id string, req creationRequest) (map[string]any, error) {
	principal, err := s.canvas.TaskPrincipal(userID)
	if err != nil {
		return nil, creationError(err)
	}
	s.locker.Lock()
	defer s.locker.Unlock()
	var out map[string]any
	err = s.store.MutateCreationRun(userID, id, func(run *model.CreationRun, repo RunTx) error {
		if err := validateCreationGuard(run, req.CreationGuard); err != nil {
			return err
		}
		if run.Status == "paused" || run.Status == "cancelled" {
			return creationConflict("请先恢复创作任务")
		}
		if run.ApprovedAt == nil {
			return creationConflict("请先确认方案")
		}
		if run.CanvasID != "" {
			if _, err := repo.CanvasProjectForUser(userID, run.CanvasID); err != nil {
				return creationConflict("已关联画布失效，请核对后继续")
			}
			out = map[string]any{"run": creationRunOutput(*run), "canvasId": run.CanvasID}
			return nil
		}
		now := time.Now()
		cid := kernel.NewID()
		raw := emptyCreationCanvas(cid, now)
		if err := repo.ValidateCanvasStorage(userID, true, int64(len(raw))); err != nil {
			return err
		}
		if err := repo.CreateCreationCanvas(principal, cid, "智能创作", raw); err != nil {
			return err
		}

		run.CanvasID = cid
		run.Revision++
		run.Status = "waiting_canvas"
		out = map[string]any{"run": creationRunOutput(*run), "canvasId": cid}
		return nil
	})
	return out, creationError(err)
}
func (s *Application) commitCreationCanvas(userID, id string, req creationRequest) (map[string]any, error) {
	s.locker.Lock()
	defer s.locker.Unlock()
	if err := canvas.ValidateSyncedPayload(req.Document, "画布"); err != nil {
		return nil, err
	}
	if err := validateCreationJSON(req.Document); err != nil {
		return nil, err
	}
	if err := s.canvas.ValidateCanvasMediaAssets(userID, req.Document); err != nil {
		return nil, err
	}
	doc, err := creationDocument(string(req.Document))
	if err != nil {
		return nil, err
	}
	var out map[string]any
	err = s.store.MutateCreationRun(userID, id, func(run *model.CreationRun, repo RunTx) error {
		if err := validateCreationGuard(run, req.CreationGuard); err != nil {
			return err
		}
		if run.Status == "paused" || run.Status == "cancelled" {
			return creationConflict("请先恢复创作任务")
		}
		if run.ApprovedAt == nil {
			return creationConflict("当前方案尚未批准")
		}
		canvas, _, before, err := canvasDocument(repo, userID, run.CanvasID)
		if err != nil {
			return err
		}
		if creationHash(before) != req.ExpectedSnapshotHash {
			return creationConflict("画布已变化，请重新读取后核对")
		}
		var ops []creationCanvasOp
		if err = json.Unmarshal([]byte(run.ApprovedOperationsJSON), &ops); err != nil {
			return err
		}
		if err = validateCreationCanvasDiff(repo, userID, run, before, doc, ops); err != nil {
			return err
		}
		previousRaw, _ := json.Marshal(before)
		if err = repo.ValidateCanvasStorage(userID, false, int64(len(req.Document)-len(previousRaw))); err != nil {
			return err
		}
		if err = repo.SaveCreationCanvas(canvas, previousRaw, req.Document); err != nil {
			return err
		}
		out = map[string]any{"snapshotHash": creationHash(doc)}
		return nil
	})
	return out, creationError(err)
}
func creationObjects(value any) (map[string]map[string]any, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, kernel.BadAuthRequest("画布节点或连线格式无效")
	}
	out := map[string]map[string]any{}
	for _, raw := range list {
		item, ok := raw.(map[string]any)
		if !ok {
			return nil, kernel.BadAuthRequest("画布对象格式无效")
		}
		id := stringValue(item["id"])
		if id == "" || out[id] != nil {
			return nil, kernel.BadAuthRequest("画布对象 ID 缺失或重复")
		}
		out[id] = item
	}
	return out, nil
}
func validateCreationCanvasDiff(repo RunTx, userID string, run *model.CreationRun, before, after map[string]any, ops []creationCanvasOp) error {
	d := creationCanvasDiff{}
	if run.ApprovedCanvasJSON != "" {
		baseline, err := creationDocument(run.ApprovedCanvasJSON)
		if err != nil {
			return err
		}
		d.baselineNodes, err = creationObjects(baseline["nodes"])
		if err != nil {
			return err
		}
	}
	if err := validateCreationDocumentFields(before, after); err != nil {
		return err
	}
	if err := d.readObjects(before, after); err != nil {
		return err
	}
	d.indexOperations(ops)
	for id, old := range d.oldNodes {
		if err := d.validateExistingNode(repo, userID, run.ID, id, old); err != nil {
			return err
		}
	}
	if err := d.validateAddedNodes(); err != nil {
		return err
	}
	return d.validateEdges()
}

func creationAddedNode(op creationCanvasOp) map[string]any {
	capability, known := capabilityregistry.BuiltinRegistry().Resolve(op.NodeType)
	width, height, title := 340.0, 240.0, "Note"
	if known {
		width, height, title = capability.DefaultWidth, capability.DefaultHeight, capability.Label
	}
	metadata := map[string]any{"content": "", "status": "idle"}
	if known && op.Metadata == nil {
		metadata = capability.Metadata("")
	}
	if op.Width != nil {
		width = *op.Width
	}
	if op.Height != nil {
		height = *op.Height
	}
	if op.Title != "" {
		title = op.Title
	}
	position := op.Position
	if position == nil {
		position = map[string]any{"x": float64(0), "y": float64(0)}
		if op.X != nil {
			position["x"] = *op.X
		}
		if op.Y != nil {
			position["y"] = *op.Y
		}
	}
	return map[string]any{"id": op.ID, "type": op.NodeType, "title": title, "position": position, "width": width, "height": height, "metadata": mergeCreationMaps(metadata, op.Metadata)}
}
