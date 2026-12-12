package canvasruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type cloudAgentCanvasMutationPlan struct {
	Args               agentCanvasArgs
	Canvas             *model.CanvasProject
	Document           map[string]any
	BeforeJSON         string
	BeforeSnapshotHash string
	Preview            cloudAgentApprovalPreview
}

func prepareCloudAgentCanvasMutation(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, contexts ...*cloudAgentCanvasWriteContext) (*cloudAgentCanvasMutationPlan, error) {
	context := FirstCloudAgentCanvasWriteContext(contexts)
	models := []*cloudAgentNodeModels{context.Models}
	args, err := DecodeCloudAgentCanvasArgs(call.Function.Arguments)
	if err != nil {
		return nil, err
	}

	// 审批预览入口的守卫：关闭连线操作后，旧操作在这里就被拒绝，既不读画布也不产生审批卡。
	if err := ValidateCloudAgentReferenceOperations(args.Ops); err != nil {
		return nil, err
	}
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	beforeRaw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	beforeDoc, _ := creationDocument(string(beforeRaw))
	beforeHash := CloudAgentCanvasHash(doc)
	// 服务端换权威：不再比对模型携带的版本令牌，改由读账本按读集判定这次操作依据的
	// 版本是否仍成立。无账本的调用方（单测等直接规划）跳过新鲜度对账，落库仍由
	// saveCreationCanvasWithHistory 的 revision CAS 串行化兜底。
	if context.RequireRead || context.Ledger != nil {
		if err := CloudAgentReadLedgerVerifyCanvasOps(context.Ledger, doc, canvas.Revision, args.Ops); err != nil {
			return nil, err
		}
	}
	// 画布级前置条件：写声明式引用字段前，历史画布必须先完成一次规范化。审批预览与
	// 实际执行共用这里，所以两侧拿到同一个 reference_migration_required。
	if err := ValidateCloudAgentReferenceDocument(doc, args.Ops); err != nil {
		return nil, err
	}
	items, err := applyCloudAgentCanvasPlan(doc, args.Ops, models...)
	if err != nil {
		return nil, err
	}
	for _, op := range args.Ops {
		if op.Type == "update_node" && op.Patch["generationSettings"] != nil {
			if err := canvasRuleReferenceError(references.ValidateGenerationReferences(doc, op.ID, nil)); err != nil {
				return nil, err
			}
		}
	}
	if err := validateCloudAgentOwnedReferences(repo, userID, doc); err != nil {
		return nil, err
	}
	if err := CloudAgentNodeModelPreview(items, doc, beforeDoc, firstCloudAgentNodeModels(models)); err != nil {
		return nil, err
	}
	return &cloudAgentCanvasMutationPlan{
		Args:               args,
		Canvas:             canvas,
		Document:           doc,
		BeforeJSON:         string(beforeRaw),
		BeforeSnapshotHash: beforeHash,
		Preview:            cloudAgentCanvasApprovalPreview(items),
	}, nil
}

func applyCloudAgentCanvasPlan(doc map[string]any, ops []agentCanvasOp, models ...*cloudAgentNodeModels) ([]cloudAgentApprovalPreviewItem, error) {
	// 计划器自身也守住引用合同：调用方即使绕过预览/执行入口直接规划，也不能把旧的
	// 连线操作、绕过 patch 或历史画布上的引用字段写入混进候选文档。
	if err := ValidateCloudAgentReferenceOperations(ops); err != nil {
		return nil, err
	}
	if err := ValidateCloudAgentReferenceDocument(doc, ops); err != nil {
		return nil, err
	}
	// The planner is also used for previews: a rejected batch must leave its
	// input untouched, including metadata maps modified by earlier operations.
	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var planned map[string]any
	if err := json.Unmarshal(encoded, &planned); err != nil {
		return nil, err
	}
	items, err := applyCloudAgentCanvasPlanInPlace(planned, ops, firstCloudAgentNodeModels(models))
	if err != nil {
		return nil, err
	}
	if err := validateCloudAgentAssetUsage(planned, ops); err != nil {
		return nil, err
	}
	if err := reconcileCanvasRuleReferences(planned, string(encoded)); err != nil {
		return nil, err
	}
	for key := range doc {
		delete(doc, key)
	}
	for key, value := range planned {
		doc[key] = value
	}
	return items, nil
}

func applyCloudAgentCanvasPlanInPlace(doc map[string]any, ops []agentCanvasOp, models *cloudAgentNodeModels) ([]cloudAgentApprovalPreviewItem, error) {
	nodes := creationMaps(doc["nodes"])
	edges := creationMaps(doc["connections"])
	items := make([]cloudAgentApprovalPreviewItem, 0, len(ops))
	for _, op := range ops {
		title, content := "", ""
		if op.Title != nil {
			title = *op.Title
		}
		if op.Content != nil {
			content = *op.Content
		}
		if err := validateCloudAgentID(op.ID, "节点或连线 ID", 80); err != nil {
			return nil, err
		}
		if op.Type == "add_node" && (utf8.RuneCountInString(content) > 1<<20 || utf8.RuneCountInString(title) > 240) {
			return nil, BadAuthRequest("节点标题或正文超出限制")
		}
		index := cloudAgentNodeIndex(nodes, op.ID)
		var item cloudAgentApprovalPreviewItem
		var err error
		switch op.Type {
		case "use_media_version", "extract_media_version":
			if index < 0 {
				return nil, NewMediaVersionError("media_version_missing", BadAuthRequest("媒体节点不存在，请重新读取画布"))
			}
			var next []map[string]any
			item, next, err = applyCloudAgentMediaVersionOp(nodes, index, op)
			if err == nil {
				nodes = next
			}
		case "add_node":
			var next []map[string]any
			next, item, err = cloudAgentPlanAddNode(doc, nodes, index, op, title, content)
			if err == nil {
				nodes = next
			}
		case "update_node":
			item, err = cloudAgentPlanUpdateNode(nodes, index, op, models)
		case "delete_node", "duplicate_node", "set_parent", "replace_text", "reorder_nodes", "reorder_rows":
			nodes, edges, item, err = applyCloudAgentExtendedOp(nodes, edges, op)
		default:
			return nil, BadAuthRequest("不支持的画布写操作")
		}
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	doc["nodes"] = nodes
	doc["connections"] = edges
	return items, nil
}

func cloudAgentPlanAddNode(doc map[string]any, nodes []map[string]any, index int, op agentCanvasOp, title, content string) ([]map[string]any, cloudAgentApprovalPreviewItem, error) {
	if index >= 0 {
		return nil, cloudAgentApprovalPreviewItem{}, BadAuthRequest("新增节点ID重复")
	}
	capability, ok := cloudAgentNodeCapabilityForType(op.NodeType)
	if strings.TrimSpace(op.NodeType) == "" {
		return nil, cloudAgentApprovalPreviewItem{}, BadAuthRequest("新增节点缺少 nodeType")
	}
	if !ok {
		return nil, cloudAgentApprovalPreviewItem{}, BadAuthRequest("不支持的节点类型")
	}
	if field, exists := capability.PatchFields["content"]; exists && field.MaxRunes > 0 && utf8.RuneCountInString(content) > field.MaxRunes {
		return nil, cloudAgentApprovalPreviewItem{}, BadAuthRequest("该类型正文超过字段限制")
	}
	x, y := cloudAgentAddNodePosition(doc, nodes, op)
	node := creationAddedNode(canvasRuleCreateNode{Type: op.Type, ID: op.ID, NodeType: op.NodeType, Title: title, X: x, Y: y, Metadata: capability.Metadata(content)})
	nodes = append(nodes, node)
	nodeTitle := cloudAgentApprovalNodeTitle(node, capability.Label)
	return nodes, cloudAgentApprovalPreviewItem{
		Operation: "add_node", NodeID: op.ID, NodeTitle: nodeTitle,
		NodeType: capability.Type, NodeTypeLabel: capability.Label,
		Summary: fmt.Sprintf("新增%s《%s》", capability.Label, nodeTitle),
	}, nil
}

func cloudAgentAddNodePosition(doc map[string]any, nodes []map[string]any, op agentCanvasOp) (*float64, *float64) {
	x, y := op.X, op.Y
	if x != nil && y != nil {
		return x, y
	}
	pending := cloudAgentLayoutNodes(map[string]any{"nodes": nodes})
	var hint *layout.Position
	if x != nil || y != nil {
		hint = &layout.Position{}
		if x != nil {
			hint.X = *x
		}
		if y != nil {
			hint.Y = *y
		}
	}
	if slot, ok := cloudAgentArrangeAddNodePosition(doc, pending, op, hint); ok {
		if x == nil {
			value := slot.X
			x = &value
		}
		if y == nil {
			value := slot.Y
			y = &value
		}
	}
	return x, y
}

func cloudAgentPlanUpdateNode(nodes []map[string]any, index int, op agentCanvasOp, models ...*cloudAgentNodeModels) (cloudAgentApprovalPreviewItem, error) {
	if len(op.Patch) == 0 {
		// 漏字段是模型照 schema 就能自己修好的参数错误：当成工具结果回给它重试，
		// 而不是判整轮失败（用户只在失败提示里看到一句"必须提供 patch"）。
		// 未知操作类型仍按准入失败终止（cloud_agent_test.go 有用例断言这一行为）。
		return cloudAgentApprovalPreviewItem{}, NewArgumentError(BadAuthRequest("更新节点必须提供 patch"))
	}
	if index < 0 {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("只能更新现有且受 Agent 支持的节点")
	}
	capability, ok := cloudAgentNodeCapabilityForNode(nodes[index])
	if !ok || !capability.CanUpdate {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("该节点类型不支持 Agent 更新")
	}
	metadata, _ := nodes[index]["metadata"].(map[string]any)
	if metadata["locked"] == true && cloudAgentPatchMovesNode(op.Patch) {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("不能修改锁定节点的位置或尺寸，请先解锁")
	}
	beforeTitle := cloudAgentApprovalNodeTitle(nodes[index], capability.Label)
	fields := cloudAgentApprovalPatchLabels(capability.PatchFields, op.Patch)
	if err := ApplyCloudAgentNodePatch(nodes[index], capability, op.Patch, firstCloudAgentNodeModels(models)); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	if _, changed := op.Patch["content"]; changed && capability.Type == "text" && op.Patch["richText"] == nil {
		delete(cloudAgentNodeMetadata(nodes[index]), "richText")
	}
	afterTitle := cloudAgentApprovalNodeTitle(nodes[index], capability.Label)
	resultTitle := ""
	if afterTitle != beforeTitle {
		resultTitle = afterTitle
	}
	return cloudAgentApprovalPreviewItem{
		Operation: "update_node", NodeID: op.ID, NodeTitle: beforeTitle, ResultTitle: resultTitle,
		NodeType: capability.Type, NodeTypeLabel: capability.Label, Fields: fields,
		Summary: fmt.Sprintf("修改%s《%s》的%s", capability.Label, beforeTitle, strings.Join(fields, "、")),
	}, nil
}

func cloudAgentCanvasApprovalPreview(items []cloudAgentApprovalPreviewItem) cloudAgentApprovalPreview {
	counts := map[string]int{}
	for _, item := range items {
		counts[item.Operation]++
	}
	parts := make([]string, 0, 3)
	if counts["add_node"] > 0 {
		parts = append(parts, fmt.Sprintf("新增 %d 个节点", counts["add_node"]))
	}
	if counts["update_node"] > 0 {
		parts = append(parts, fmt.Sprintf("修改 %d 个节点", counts["update_node"]))
	}
	for _, kind := range []struct{ operation, label string }{{"delete_node", "删除节点"}, {"duplicate_node", "复制节点"}, {"set_parent", "调整分组"}, {"replace_text", "精确编辑正文"}, {"reorder_nodes", "调整节点顺序"}, {"reorder_rows", "调整表格行顺序"}} {
		if counts[kind.operation] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d 项", kind.label, counts[kind.operation]))
		}
	}
	return cloudAgentApprovalPreview{
		Kind: "canvas_mutation", Title: "确认画布修改",
		Description: fmt.Sprintf("Agent 准备%s。请确认目标节点和修改字段；批准后才会写入画布。", strings.Join(parts, "，")),
		Items:       items,
	}
}

func cloudAgentApprovalPatchLabels(fields map[string]capability.PatchField, patch map[string]any) []string {
	keys := make([]string, 0, len(patch))
	for key := range patch {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		left, right := fields[keys[i]], fields[keys[j]]
		if left.Order != right.Order {
			return left.Order < right.Order
		}
		return keys[i] < keys[j]
	})
	labels := make([]string, 0, len(keys))
	for _, key := range keys {
		if field, ok := fields[key]; ok {
			labels = append(labels, field.Label)
		}
	}
	return labels
}

func cloudAgentNodeIndex(nodes []map[string]any, id string) int {
	for index, node := range nodes {
		if stringValue(node["id"]) == id {
			return index
		}
	}
	return -1
}

func cloudAgentApprovalCallHash(call cloudAgentCall) string {
	// Tool-call IDs are transport metadata and may be regenerated when the
	// model retries the same approved operation. Hash only the operation
	// payload so approval survives a retry with a different call ID. A media
	// snapshot hash is also a concurrency hint, not generation input: the
	// server revalidates the prepared dependency hash below, which deliberately
	// ignores layout-only edits such as moving a node.
	arguments := call.Function.Arguments
	if call.Function.Name == "generate_media" {
		var object map[string]any
		if err := json.Unmarshal([]byte(arguments), &object); err == nil {
			delete(object, "snapshotHash")
			if raw, err := json.Marshal(object); err == nil {
				arguments = string(raw)
			}
		}
	}
	payload := struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}{Name: call.Function.Name, Arguments: arguments}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
