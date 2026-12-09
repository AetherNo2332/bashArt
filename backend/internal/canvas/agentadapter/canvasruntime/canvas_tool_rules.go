package canvasruntime

import (
	"context"
	"fmt"
	"yingce/backend/internal/canvas/connection"
	"yingce/backend/internal/repository"
)

func cloudAgentCanvasWriteTool(name string) bool {
	switch name {
	case "canvas_apply_ops", "canvas_undo", "canvas_redo", "canvas_bind_asset", "canvas_arrange_nodes", "storyboard", "canvas_edit_batch_table", "canvas_create_character":
		return true
	default:
		return false
	}
}

func applyCloudAgentCanvas(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, writer DocumentWriter, recorder ...cloudAgentMutationRecorder) (any, error) {
	return applyCloudAgentCanvasWithModels(repo, userID, canvasID, call, writer, nil, recorder...)
}

func applyCloudAgentCanvasWithModels(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, writer DocumentWriter, models *cloudAgentNodeModels, recorder ...cloudAgentMutationRecorder) (any, error) {
	return applyCloudAgentCanvasWithContext(repo, userID, canvasID, call, writer, &cloudAgentCanvasWriteContext{Models: models}, recorder...)
}

func applyCloudAgentCanvasWithContext(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, writer DocumentWriter, writeCtx *cloudAgentCanvasWriteContext, recorder ...cloudAgentMutationRecorder) (any, error) {
	// 真实执行入口的独立复核：审批记录可能是关闭连线操作之前留下的，恢复后不能靠旧批准
	// 把已停用的操作写进画布。预览入口的校验不能替写入路径背书。
	pending, err := DecodeCloudAgentCanvasArgs(call.Function.Arguments)
	if err != nil {
		return nil, err
	}
	if err = ValidateCloudAgentReferenceOperations(pending.Ops); err != nil {
		return nil, err
	}
	var out any
	err = repo.CanvasAtomicWrite(context.Background(), userID, canvasID, func(tx *repository.Repository) error {
		plan, err := prepareCloudAgentCanvasMutation(tx, userID, canvasID, call, writeCtx)
		if err != nil {
			return err
		}
		beforeRevision := plan.Canvas.Revision
		if err = saveCanvasRuleDocument(writer, tx, plan.Canvas, plan.Document); err != nil {
			return err
		}
		if len(recorder) > 0 && recorder[0] != nil {
			if err := recorder[0](tx, cloudAgentMutationInput{
				UserID:         userID,
				CanvasID:       canvasID,
				StepID:         call.ID,
				Operation:      "canvas_apply_ops",
				BeforeRevision: beforeRevision,
				AfterRevision:  plan.Canvas.Revision,
				BeforeJSON:     plan.BeforeJSON,
				Preview:        &plan.Preview,
			}); err != nil {
				return err
			}
		}
		out = map[string]any{"canvasId": canvasID, "summary": fmt.Sprintf("已完成 %d 项画布操作", len(plan.Args.Ops)), "preview": plan.Preview}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func validateCloudAgentConnection(nodes []map[string]any, fromID, toID string, existingConnections ...[]map[string]any) error {
	if err := validateCloudAgentID(fromID, "来源节点 ID", 80); err != nil {
		return err
	}
	if err := validateCloudAgentID(toID, "目标节点 ID", 80); err != nil {
		return err
	}
	if fromID == toID {
		return BadAuthRequest("连线不能指向自身")
	}
	var from, to map[string]any
	for _, node := range nodes {
		if stringValue(node["id"]) == fromID {
			from = node
		}
		if stringValue(node["id"]) == toID {
			to = node
		}
	}
	if from == nil || to == nil {
		return BadAuthRequest("连线端点不存在")
	}
	fromCapability, fromKnown := cloudAgentNodeCapabilityForNode(from)
	toCapability, toKnown := cloudAgentNodeCapabilityForNode(to)
	if !fromKnown || !toKnown {
		return BadAuthRequest("连线包含当前 Agent 不支持的节点类型")
	}
	if !fromCapability.Connection.CanGraphSource {
		return BadAuthRequest(fmt.Sprintf("来源节点类型 %s 没有输出连接端口", fromCapability.Type))
	}
	if !toCapability.Connection.CanGraphTarget {
		return BadAuthRequest(fmt.Sprintf("目标节点类型 %s 没有输入连接端口", toCapability.Type))
	}
	connections := []map[string]any{}
	if len(existingConnections) > 0 {
		connections = existingConnections[0]
	}
	if err := cloudAgentManualGraphInputError(nodes, from, to, connections); err != nil {
		return err
	}
	if maxInputs := connection.GraphInputLimit(toCapability.Type); maxInputs > 0 {
		inputIDs := map[string]bool{}
		for _, edge := range connections {
			if stringValue(edge["toNodeId"]) == toID {
				inputIDs[stringValue(edge["fromNodeId"])] = true
			}
		}
		inputIDs[fromID] = true
		if len(inputIDs) > maxInputs {
			return BadAuthRequest(fmt.Sprintf("%s最多连接 %d 个输入", toCapability.Label, maxInputs))
		}
	}
	return nil
}

func cloudAgentManualGraphInputError(nodes []map[string]any, from, to map[string]any, connections []map[string]any) error {
	edges := make([]connection.Edge, 0, len(connections))
	for _, edge := range connections {
		edges = append(edges, cloudAgentConnectionEdge(edge))
	}
	candidate := connection.Edge{From: stringValue(from["id"]), To: stringValue(to["id"])}
	if err := connection.ValidateManualInputs(cloudAgentConnectionNodes(nodes), edges, candidate); err != nil {
		return BadAuthRequest(err.Error())
	}
	return nil
}

func cloudAgentInputKindLabel(kind string) string {
	switch kind {
	case "image":
		return "图片"
	case "video":
		return "视频"
	case "audio":
		return "音频"
	default:
		return "文本"
	}
}

func cloudAgentNodeTypes() map[string]any {
	types := make([]map[string]any, 0, len(canvasCapabilityRegistry.List()))
	for _, capability := range canvasCapabilityRegistry.List() {
		item := map[string]any{
			"type":        capability.Type,
			"label":       capability.Label,
			"purpose":     capability.Purpose,
			"defaultSize": map[string]any{"width": capability.DefaultWidth, "height": capability.DefaultHeight},
			"canUpdate":   capability.CanUpdate,
		}
		if variant := capability.Variant; variant != nil {
			// 变体不能 add_node；画布里按 type+metadata.workflowKind 识别，读取结果以 kind 标出。
			item["canvasNodeType"], item["workflowKind"], item["creatable"] = variant.BaseType, variant.WorkflowKind, false
		}
		if len(capability.GoodFor) > 0 {
			item["goodFor"] = capability.GoodFor
		}
		if len(capability.NotIdealFor) > 0 {
			item["notIdealFor"] = capability.NotIdealFor
		}
		if len(capability.Tradeoffs) > 0 {
			item["tradeoffs"] = capability.Tradeoffs
		}
		if len(capability.Actions) > 0 {
			item["actions"] = capability.Actions
		}
		if capability.CanUpdate {
			fields := map[string]any{}
			for key, field := range capability.PatchFields {
				definition := field.JSONSchema()
				if field.Description != "" {
					definition["description"] = field.Description
				}
				definition = CloudAgentNodeModelPatchSchema(key, definition)
				definition["label"], definition["displayOrder"] = field.Label, field.Order
				fields[key] = definition
			}
			item["updateFields"] = fields
		}
		item["operations"] = []string{"delete_node", "duplicate_node", "set_parent", "reorder_nodes"}
		if capability.InputKind != "" {
			item["inputKind"] = capability.InputKind
		}
		if capability.GenerationMode != "" && cloudAgentGenerationModeSupported(capability.GenerationMode) {
			item["generationMode"] = capability.GenerationMode
		}
		if len(capability.Connection.AcceptedInputKinds) > 0 {
			item["acceptedInputKinds"] = capability.Connection.AcceptedInputKinds
		}
		if len(capability.Connection.RejectedInputKinds) > 0 {
			item["rejectedInputKinds"] = capability.Connection.RejectedInputKinds
		}
		if capability.Connection.MaxInputCount > 0 {
			item["maxInputCount"] = capability.Connection.MaxInputCount
		}
		item["canSource"] = capability.Connection.CanSource
		item["canTarget"] = capability.Connection.CanTarget
		item["canReference"] = capability.Connection.CanReference
		types = append(types, item)
	}
	return map[string]any{"schemaVersion": 2, "nodes": types, "selectionGuide": []string{
		"单个画面、一次性提示词或快速试验通常使用文本/Markdown与媒体节点更轻量。",
		"多镜头、连续性、逐镜审查、逐镜生成或需要后续维护时，分镜脚本通常更合适。",
		"媒体节点只承载单个生成目标，不替代多镜头结构；选择媒体节点后还要用 model_list 按生成模式和本次真实参考节点筛选模型。",
		"节点选择由Agent结合用户目标决定；不要为了形式创建复杂节点，也不要用普通文本伪装成结构化分镜。",
	}}
}
