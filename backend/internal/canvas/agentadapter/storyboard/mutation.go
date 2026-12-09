package storyboard

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"

	"yingce/backend/internal/canvas/capability"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const MaxRows = 100

var TextFields = []string{
	"plotDescription", "dialogue", "videoMotionPrompt", "imageGenerationPrompt", "camera", "motion", "shotSize",
	"emotion", "lightingAndAtmosphere", "audioEffects", "narrativeIntent", "viewerPOV", "performanceBlocking",
	"timeBeats", "continuityOut", "negativePrompt",
}

type CreateArgs struct {
	References       []string         `json:"references,omitempty"`
	SnapshotHash     string           `json:"snapshotHash"`
	NodeID           string           `json:"nodeId"`
	Title            string           `json:"title"`
	Rows             []map[string]any `json:"rows"`
	ReferenceNodeIDs []string         `json:"referenceNodeIds,omitempty"`
	X                *float64         `json:"x"`
	Y                *float64         `json:"y"`
}

type EditArgs struct {
	OperationID        string           `json:"operationId,omitempty"`
	StoryboardRevision string           `json:"storyboardRevision,omitempty"`
	Updates            []RowUpdate      `json:"updates,omitempty"`
	Rows               []map[string]any `json:"rows,omitempty"`
	NewRows            []map[string]any `json:"newRows,omitempty"`
	RemoveRowIDs       []string         `json:"removeRowIds,omitempty"`
	RowIDs             []string         `json:"rowIds,omitempty"`
	References         []string         `json:"references,omitempty"`
	Assets             []Asset          `json:"assets,omitempty"`
	SnapshotHash       string           `json:"snapshotHash"`
	NodeID             string           `json:"nodeId"`
	Action             string           `json:"action"`
	RowID              string           `json:"rowId"`
	Patch              map[string]any   `json:"patch"`
	ReferenceNodeIDs   []string         `json:"referenceNodeIds,omitempty"`
	OutputMode         string           `json:"outputMode,omitempty"`
	OutputNodeID       string           `json:"outputNodeId,omitempty"`
}

type RowUpdate struct {
	RowID string         `json:"rowId"`
	Patch map[string]any `json:"patch"`
}

type MutationPlan struct {
	Canvas             *model.CanvasProject
	Document           map[string]any
	BeforeJSON         string
	BeforeSnapshotHash string
	Preview            agentadapter.MutationPreview
}

func (a *Adapter) ArgumentError(action string) error {
	return a.host.ArgumentError(kernel.BadAuthRequest(fmt.Sprintf("%s分镜工具参数无效：仅允许工具 schema 中声明的字段，请重新读取分镜并按结构化参数重试", action)))
}

func RowSchema() map[string]any {
	fields := capability.StoryboardRowFields()
	properties := map[string]any{}
	for _, key := range append([]string{"durationSeconds"}, TextFields...) {
		properties[key] = fields[key].JSONSchema()
	}
	properties["plotDescription"].(map[string]any)["description"] = "镜头创作说明。可在同一文本中组织构图、动作、表演、节拍、光影和连续性；不必拆成多列。"
	properties["imageGenerationPrompt"].(map[string]any)["description"] = "可选静态关键帧提示词覆盖；省略时使用镜头创作说明。"
	properties["videoMotionPrompt"].(map[string]any)["description"] = "可选视频提示词覆盖；省略时使用镜头创作说明。"
	properties["assets"] = AssetsSchema()
	return map[string]any{"type": "object", "properties": properties, "required": []string{"durationSeconds"}, "additionalProperties": false,
		"anyOf": []map[string]any{
			{"properties": map[string]any{"plotDescription": map[string]any{"minLength": 1}}, "required": []string{"plotDescription"}},
			{"properties": map[string]any{"videoMotionPrompt": map[string]any{"minLength": 1}}, "required": []string{"videoMotionPrompt"}},
		}}
}
func PatchSchema() map[string]any {
	schema := RowSchema()
	properties := schema["properties"].(map[string]any)
	delete(properties, "locked")
	delete(properties, "mediaReview")
	delete(schema, "required")
	delete(schema, "anyOf")
	schema["minProperties"] = 1
	return schema
}

func ValidateRow(row map[string]any, requireDescription bool) error {
	if row == nil {
		return kernel.BadAuthRequest("分镜行不能为空")
	}
	if duration, ok := row["durationSeconds"]; !ok {
		return kernel.BadAuthRequest("每个分镜行必须有 durationSeconds")
	} else if value, ok := duration.(float64); !ok || value <= 0 {
		return kernel.BadAuthRequest("分镜时长必须是大于零的数字")
	}
	if err := capability.ValidateEditableFields(capability.StoryboardRowFields(), row); err != nil {
		return kernel.BadAuthRequest(err.Error())
	}
	if requireDescription {
		plot := strings.TrimSpace(kernel.StringValue(row["plotDescription"]))
		motion := strings.TrimSpace(kernel.StringValue(row["videoMotionPrompt"]))
		if plot == "" && motion == "" {
			return kernel.BadAuthRequest("新增镜头需要画面描述或视频提示词")
		}
	}
	return nil
}

func NormalizeRows(rows []map[string]any, userID, nodeID, seed string) ([]any, error) {
	if len(rows) < 1 || len(rows) > MaxRows {
		return nil, kernel.BadAuthRequest("分镜脚本必须包含 1 到 100 个镜头")
	}
	out := make([]any, 0, len(rows))
	for index, input := range rows {
		if err := ValidateRow(input, true); err != nil {
			return nil, err
		}
		row := RowDefaults()
		for key, value := range input {
			row[key] = value
		}
		row["id"] = deterministicID(userID, fmt.Sprintf("storyboard:%s:%s:%d", nodeID, seed, index+1))
		row["shotNumber"] = float64(index + 1)
		out = append(out, row)
	}
	return out, nil
}

func NodeFromDocument(doc map[string]any, nodeID string) (map[string]any, map[string]any, []map[string]any, error) {
	for _, node := range mapsOf(doc["nodes"]) {
		if kernel.StringValue(node["id"]) != nodeID {
			continue
		}
		if kernel.StringValue(node["type"]) != "script" {
			return nil, nil, nil, kernel.BadAuthRequest("目标节点不是分镜脚本节点")
		}
		metadata, ok := node["metadata"].(map[string]any)
		if !ok {
			return nil, nil, nil, kernel.BadAuthRequest("分镜节点数据格式无效")
		}
		storyboard, ok := metadata["storyboard"].(map[string]any)
		if !ok {
			return nil, nil, nil, kernel.BadAuthRequest("分镜节点缺少结构化表格")
		}
		rows := mapsOf(storyboard["rows"])
		if len(rows) > MaxRows {
			return nil, nil, nil, kernel.BadAuthRequest("分镜脚本超过100个镜头限制")
		}
		ids := map[string]bool{}
		for _, row := range rows {
			rowID := kernel.StringValue(row["id"])
			if err := validateID(rowID, "分镜行ID", 120); err != nil || ids[rowID] {
				return nil, nil, nil, kernel.BadAuthRequest("分镜节点包含无效或重复的镜头行ID")
			}
			ids[rowID] = true
		}
		return node, storyboard, rows, nil
	}
	return nil, nil, nil, kernel.BadAuthRequest("未找到当前画布的分镜脚本节点")
}

func (a *Adapter) PrepareCreate(repo *repository.Repository, userID, canvasID string, source CallSource) (*MutationPlan, error) {
	call := source.StoryboardCall()
	var args CreateArgs
	if err := agenttool.DecodeJSONObject(call.Arguments, &args); err != nil {
		return nil, a.ArgumentError("创建")
	}
	if err := normalizeCreateIdentity(&args, userID, canvasID, call.ID); err != nil {
		return nil, err
	}
	canvas, doc, beforeJSON, err := documentWithJSON(repo, userID, canvasID)
	if err != nil {
		return nil, err
	}
	beforeHash := a.host.CanvasHash(doc)
	if beforeHash != args.SnapshotHash {
		return nil, a.host.SnapshotConflict("画布已变化，本次未写入；请重新读取并重新申请审批")
	}
	// 创建时不带引用声明的分镜在历史画布上仍然允许；带 referenceNodeIds 或行 assetBindings
	// 才要求先完成规范化（否则服务端不会派生托管连接）。
	if CreateWritesReferences(args) {
		if err := a.host.ValidateReferenceMigration(doc); err != nil {
			return nil, err
		}
	}
	for _, node := range mapsOf(doc["nodes"]) {
		if kernel.StringValue(node["id"]) == args.NodeID {
			return nil, kernel.BadAuthRequest("分镜节点ID已存在")
		}
	}
	if args.References != nil {
		if args.ReferenceNodeIDs != nil {
			return nil, kernel.BadAuthRequest("references 与 referenceNodeIds 不能同时提交")
		}
		args.ReferenceNodeIDs, err = a.ResolveBusinessReferences(doc, args.References)
		if err != nil {
			return nil, err
		}
	}
	for index, row := range args.Rows {
		normalized, err := a.NormalizePatch(doc, row)
		if err != nil {
			return nil, err
		}
		args.Rows[index] = normalized
	}
	rows, err := NormalizeRows(args.Rows, userID, args.NodeID, call.ID)
	if err != nil {
		return nil, err
	}
	for _, row := range args.Rows {
		if err := ValidateReferences(doc, row); err != nil {
			return nil, err
		}
	}
	if (args.X == nil) != (args.Y == nil) {
		return nil, kernel.BadAuthRequest("显式位置需要同时提供 x 和 y")
	}
	node := a.host.CreateNode(doc, args, rows)
	doc["nodes"] = append(mapsOf(doc["nodes"]), node)
	if args.ReferenceNodeIDs != nil {
		nodeMetadata(node)["storyboard"].(map[string]any)["referenceNodeIds"] = args.ReferenceNodeIDs
	}
	if err := a.ReconcileReferenceFields(doc, beforeJSON); err != nil {
		return nil, err
	}
	return &MutationPlan{
		Canvas: canvas, Document: doc, BeforeJSON: beforeJSON, BeforeSnapshotHash: beforeHash,
		Preview: agentadapter.MutationPreview{Kind: "canvas_mutation", Title: "确认创建分镜脚本", Description: fmt.Sprintf("Agent 准备创建分镜脚本《%s》，包含 %d 个镜头。批准后才会写入画布。", args.Title, len(rows)), Items: []agentadapter.MutationPreviewItem{{Operation: "create_storyboard", NodeID: args.NodeID, NodeTitle: args.Title, NodeType: "script", NodeTypeLabel: "分镜脚本", Summary: fmt.Sprintf("创建分镜脚本《%s》（%d个镜头）", args.Title, len(rows))}}},
	}, nil
}

func (a *Adapter) PrepareEdit(repo *repository.Repository, userID, canvasID string, source CallSource) (*MutationPlan, error) {
	call := source.StoryboardCall()
	var args EditArgs
	if err := agenttool.DecodeJSONObject(call.Arguments, &args); err != nil {
		return nil, a.ArgumentError("编辑")
	}
	if args.Action == "update" && len(args.Updates) > 0 {
		args.Action = "batch_update"
	}
	if args.SnapshotHash == "" || args.NodeID == "" {
		return nil, kernel.BadAuthRequest("编辑分镜需要快照和节点ID")
	}
	if args.Action != "write_rows" && (args.NewRows != nil || args.RemoveRowIDs != nil) {
		return nil, kernel.BadAuthRequest("newRows 与 removeRowIds 仅用于 write_rows")
	}
	if args.StoryboardRevision != "" && !ScopedEdit(args) {
		return nil, a.host.FieldError("storyboardRevision", "invalid_revision_scope", "表级版本仅用于纯创作字段 update/batch_update")
	}
	if err := ValidateEditShape(args); err != nil {
		return nil, err
	}
	if UsesReferences(args.Action) {
		return a.PrepareReferenceEdit(repo, userID, canvasID, args)
	}
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	beforeHash := a.host.CanvasHash(doc)
	if err := a.ValidateRevision(repo, userID, canvasID, doc, args); err != nil {
		return nil, err
	}
	if EditWritesReferences(args) {
		if err := a.host.ValidateReferenceMigration(doc); err != nil {
			return nil, err
		}
	}
	return a.PrepareEditFromDocument(repo, canvas, call, args, doc, beforeHash)
}

func (a *Adapter) PrepareEditFromDocument(repo *repository.Repository, canvas *model.CanvasProject, source CallSource, args EditArgs, doc map[string]any, beforeHash string) (*MutationPlan, error) {
	call := source.StoryboardCall()
	beforeRaw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	beforeJSON := string(beforeRaw)
	node, board, rows, err := NodeFromDocument(doc, args.NodeID)
	if err != nil {
		return nil, err
	}
	if err := a.ValidateDirectWriteTarget(node, args.Action); err != nil {
		return nil, err
	}
	next, fields, err := a.PlanDocumentRows(repo, canvas, doc, rows, args, call)
	if err != nil {
		return nil, err
	}
	board["rows"] = MapsAsAny(next)
	if err := a.ReconcileReferenceFields(doc, beforeJSON); err != nil {
		return nil, err
	}
	return &MutationPlan{
		Canvas: canvas, Document: doc, BeforeJSON: beforeJSON, BeforeSnapshotHash: beforeHash,
		Preview: EditPreview(node, args, rows, fields),
	}, nil
}

func ValidateEditShape(args EditArgs) error {
	if UsesReferences(args.Action) && (args.Updates != nil || args.Rows != nil) {
		return kernel.BadAuthRequest("引用或产物归属动作不接受 updates 或 rows")
	}
	return nil
}

func UsesReferences(action string) bool {
	return SharedAction(action) || action == "bind_output" || action == "unbind_output"
}

func (a *Adapter) PlanDocumentRows(repo *repository.Repository, canvas *model.CanvasProject, doc map[string]any, rows []map[string]any, args EditArgs, source CallSource) ([]map[string]any, []string, error) {
	call := source.StoryboardCall()
	mutationID := call.MutationID
	if mutationID == "" {
		// Internal callers outside the runtime have no run/step context. Scope
		// their deterministic preparation to the exact document version.
		mutationID = call.ID + ":" + args.SnapshotHash
	}
	next, fields, err := a.PlanRows(doc, rows, args, canvas.UserID, mutationID)
	if err != nil {
		return nil, nil, err
	}
	if args.Action == "remove" || len(args.RemoveRowIDs) != 0 {
		ids := append(append([]string(nil), args.RowIDs...), args.RemoveRowIDs...)
		if args.RowID != "" {
			ids = append(ids, args.RowID)
		}
		for _, id := range ids {
			if err := a.ValidateOccupancy(repo, canvas.UserID, canvas.ID, args.NodeID, id, ""); err != nil {
				return nil, nil, err
			}
		}
	}
	return next, fields, nil
}

func EditPreview(node map[string]any, args EditArgs, rows []map[string]any, fields []string) agentadapter.MutationPreview {
	details := []string{}
	for _, row := range rows {
		id := kernel.StringValue(row["id"])
		selected := id == args.RowID || containsString(args.RowIDs, id) || containsString(args.RemoveRowIDs, id)
		for _, update := range args.Updates {
			selected = selected || id == update.RowID
		}
		if selected {
			details = append(details, fmt.Sprintf("镜头 %v", row["shotNumber"]))
		}
	}
	if AssetAction(args.Action) {
		for _, asset := range args.Assets {
			details = append(details, kernel.TruncateRunes(asset.Ref, 120)+" · "+asset.Role)
		}
		if len(args.Assets) == 0 {
			details = append(details, "清空所选镜头的资产声明与旧角色列表，共享引用保留")
		}
	}
	if len(args.NewRows) > 0 {
		details = append(details, fmt.Sprintf("新增 %d 镜", len(args.NewRows)))
	}
	return agentadapter.MutationPreview{
		Kind: "canvas_mutation", Title: "确认修改分镜", Description: "整批校验并修改所选镜头的创作内容或资产引用。",
		Items: []agentadapter.MutationPreviewItem{{Operation: "edit_storyboard", NodeID: args.NodeID, NodeTitle: kernel.StringValue(node["title"]), NodeType: "script", NodeTypeLabel: "分镜脚本", Fields: fields, Details: details, Summary: fmt.Sprintf("%s：%s", args.Action, kernel.StringValue(node["title"]))}},
	}
}

func (a *Adapter) ValidateDirectWriteTarget(node map[string]any, action string) error {
	if action == "write_rows" && nodeMetadata(node)["locked"] == true {
		return a.host.FieldError("nodeId", "locked", "分镜表已锁定，本次未写入")
	}
	return nil
}
func (a *Adapter) ApplyMutation(repo *repository.Repository, userID, canvasID string, source CallSource, policy platform.RuntimePolicySetting, recorder ...Recorder) (any, error) {
	call := source.StoryboardCall()
	var result any
	err := repo.CanvasAtomicWrite(context.Background(), userID, canvasID, func(tx *repository.Repository) error {
		var err error
		result, err = a.ApplyMutationAtomic(tx, userID, canvasID, call, policy, recorder...)
		return err
	})
	return result, err
}

func (a *Adapter) ApplyMutationAtomic(repo *repository.Repository, userID, canvasID string, source CallSource, policy platform.RuntimePolicySetting, recorder ...Recorder) (any, error) {
	call := source.StoryboardCall()
	if result, found, err := a.Replay(repo, userID, canvasID, call); found || err != nil {
		return result, err
	}
	var plan *MutationPlan
	var err error
	if call.Name == "canvas_create_storyboard" {
		plan, err = a.PrepareCreate(repo, userID, canvasID, call)
	} else {
		plan, err = a.PrepareEdit(repo, userID, canvasID, call)
	}
	if err != nil {
		return nil, err
	}
	receipt, err := a.MutationReceipt(plan, call)
	if err != nil {
		return nil, err
	}
	beforeRevision := plan.Canvas.Revision
	if err := a.host.SaveDocument(repo, plan.Canvas, plan.Document, policy); err != nil {
		return nil, err
	}
	revision, err := a.Revision(repo, userID, canvasID, plan.Document, kernel.StringValue(receipt["nodeId"]))
	if err != nil {
		return nil, err
	}
	receipt["storyboardRevision"] = revision
	if len(recorder) > 0 && recorder[0] != nil {
		if err := recorder[0].RecordStoryboard(repo, MutationInput{UserID: userID, CanvasID: canvasID, StepID: call.ID, Operation: call.Name, BeforeRevision: beforeRevision, AfterRevision: plan.Canvas.Revision, BeforeJSON: plan.BeforeJSON, Preview: &plan.Preview}); err != nil {
			return nil, err
		}
	}
	if err := a.StoreOperation(repo, userID, canvasID, call, receipt); err != nil {
		return nil, err
	}
	return receipt, nil
}

func MapsAsAny(values []map[string]any) []any {
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = value
	}
	return out
}

func ReadResult(view any, nodeID string) (map[string]any, error) {
	state, ok := view.(map[string]any)
	if !ok {
		return nil, kernel.BadAuthRequest("分镜读取结果无效")
	}
	nodes, _ := state["nodes"].([]any)
	if len(nodes) != 1 {
		return nil, kernel.BadAuthRequest("分镜读取结果缺少目标节点")
	}
	node, ok := nodes[0].(map[string]any)
	if !ok {
		return nil, kernel.BadAuthRequest("分镜读取结果格式无效")
	}
	storyboard, ok := node["storyboard"].(map[string]any)
	if !ok {
		return nil, kernel.BadAuthRequest("分镜读取结果缺少镜头行")
	}
	rows, _ := storyboard["rows"].([]any)
	for _, value := range rows {
		if row, ok := value.(map[string]any); ok {
			if id, exists := row["id"]; exists {
				row["rowId"] = id
				delete(row, "id")
			}
		}
	}
	return map[string]any{
		"nodeId":       nodeID,
		"title":        node["title"],
		"snapshotHash": state["snapshotHash"],
		"storyboard":   storyboard,
	}, nil
}

func TextField(target string) bool {
	for _, field := range TextFields {
		if field == target {
			return true
		}
	}
	return false
}

func RowDefaults() map[string]any {
	row := map[string]any{
		"characters":      []any{},
		"mustHave":        []any{},
		"optionalDetails": []any{},
		"assetBindings":   []any{},
		"status":          "idle",
	}
	for _, field := range TextFields {
		row[field] = ""
	}
	return row
}

func ValidateReferences(doc, row map[string]any) error {
	nodes := map[string]map[string]any{}
	for _, node := range mapsOf(doc["nodes"]) {
		nodes[kernel.StringValue(node["id"])] = node
	}
	if err := ValidateRowCharacters(nodes, row); err != nil {
		return err
	}
	if err := ValidateRowBindings(nodes, row); err != nil {
		return err
	}
	return ValidateSourceRange(row)
}

// ValidateRowCharacters 校验角色：名称必填，图片引用必须是
// 画布内图片或绘图节点。
func ValidateRowCharacters(nodes map[string]map[string]any, row map[string]any) error {
	for _, character := range mapsOf(row["characters"]) {
		if strings.TrimSpace(kernel.StringValue(character["characterName"])) == "" {
			return kernel.BadAuthRequest("分镜角色名称不能为空")
		}
		if id := kernel.StringValue(character["characterImageNodeId"]); id != "" {
			node := nodes[id]
			if node == nil || (kernel.StringValue(node["type"]) != "image" && kernel.StringValue(node["type"]) != "drawing") {
				return kernel.BadAuthRequest("分镜角色图片必须引用当前画布内图片或绘图节点")
			}
		}
	}
	return nil
}

// ValidateRowBindings 校验资产绑定：引用必须是画布内唯一节点，
// 且节点类型符合引用角色。
func ValidateRowBindings(nodes map[string]map[string]any, row map[string]any) error {
	seen := map[string]bool{}
	for _, binding := range mapsOf(row["assetBindings"]) {
		id := kernel.StringValue(binding["nodeId"])
		node := nodes[id]
		if validateID(id, "资产节点ID", 80) != nil || node == nil || seen[id] {
			return kernel.BadAuthRequest("分镜资产引用必须是当前画布内唯一节点")
		}
		seen[id] = true
		kind := kernel.StringValue(node["type"])
		if kind == "drawing" {
			kind = "image"
		}
		if characterNode(node) {
			kind = "character"
		}
		if !RoleAllowsKind(kernel.StringValue(binding["role"]), kind) {
			return kernel.BadAuthRequest("分镜资产类型不符合引用角色")
		}
	}
	return nil
}

// RoleAllowsKind 判断引用角色是否接受该节点类型：角色引用图片
// 或角色，画面元素只接受图片，运动接受图片或视频，音频只接受音频。
func RoleAllowsKind(role, kind string) bool {
	switch role {
	case "character":
		return kind == "image" || kind == "character"
	case "environment", "wardrobe", "prop", "weapon", "style":
		return kind == "image"
	case "motion":
		return kind == "image" || kind == "video"
	case "audio":
		return kind == "audio"
	}
	return false
}

func ValidateSourceRange(row map[string]any) error {
	start, hasStart := row["sourceStartMs"].(float64)
	end, hasEnd := row["sourceEndMs"].(float64)
	if hasStart && hasEnd && end < start {
		return kernel.BadAuthRequest("分镜来源结束时间不能早于开始时间")
	}
	if frame, exists := row["keyframeTimeMs"].(float64); exists && ((hasStart && frame < start) || (hasEnd && frame > end)) {
		return kernel.BadAuthRequest("分镜关键帧时间必须位于来源时间范围内")
	}
	return nil
}
