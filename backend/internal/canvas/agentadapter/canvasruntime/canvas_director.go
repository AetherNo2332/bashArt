package canvasruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"
	"unicode/utf8"
	agenttool "yingce/backend/internal/agent/tool"
	previsagent "yingce/backend/internal/canvas/agentadapter/previs"
	previs "yingce/backend/internal/canvas/previs"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/repository"
)

func cloudAgentPrevisError(err error) error {
	var argument *previsagent.ArgumentError
	if !errors.As(err, &argument) {
		return err
	}
	if argument.Field == "" {
		return cloudAgentJSONArgumentError(argument.Cause)
	}
	return NewFieldArgumentError(NewArgumentError(argument.Cause), argument.Field, argument.Issue)
}

const (
	cloudAgentDirectorPreviewDefault   = 120 * time.Second
	cloudAgentDirectorPreviewMax       = 30 * time.Minute
	cloudAgentDirectorWorkstationW     = 520.0
	cloudAgentDirectorWorkstationH     = 340.0
	cloudAgentDirectorViewportReason   = "director_viewport_unavailable"
	cloudAgentDirectorPreviewNotFound  = kernel.ErrorReason("director_preview_not_found")
	cloudAgentDirectorPreviewErrorMax  = 500
	cloudAgentDirectorPreviewWaitKind  = "director_preview"
	cloudAgentDirectorPreviewWaitLabel = "等待导演台浏览器视口录制预演"
)

var cloudAgentDirectorActions = []string{"read", "create_scene", "apply_patch", "preview"}

type cloudAgentDirectorArgs struct {
	Action   string          `json:"action"`
	NodeID   string          `json:"nodeId"`
	SceneID  string          `json:"sceneId"`
	ShotID   string          `json:"shotId"`
	Template string          `json:"template"`
	Title    string          `json:"title"`
	Patch    json.RawMessage `json:"patch"`
	// 服务端内部兼容字段：模型可见面已退役（窗口 B1），仅预演/预览内部沿用，不进 schema；运行时字段清理见窗口 C。
	ExpectedSceneHash string `json:"expectedSceneHash"`
}

type cloudAgentDirectorPreview struct {
	RequestID string    `json:"requestId"`
	CallID    string    `json:"callId"`
	CanvasID  string    `json:"canvasId"`
	NodeID    string    `json:"nodeId,omitempty"`
	SceneID   string    `json:"sceneId"`
	ShotID    string    `json:"shotId"`
	Duration  float64   `json:"duration"`
	FPS       int       `json:"fps"`
	Deadline  time.Time `json:"deadline"`
}

func cloudAgentDirectorPreviewTimeout() time.Duration {
	raw := strings.TrimSpace(os.Getenv("CANVAS_AGENT_DIRECTOR_PREVIEW_TIMEOUT"))
	if raw == "" {
		return cloudAgentDirectorPreviewDefault
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		var seconds int
		if _, scanErr := fmt.Sscanf(raw, "%d", &seconds); scanErr != nil || fmt.Sprint(seconds) != raw {
			return cloudAgentDirectorPreviewDefault
		}
		value = time.Duration(seconds) * time.Second
	}
	if value <= 0 || value > cloudAgentDirectorPreviewMax {
		return cloudAgentDirectorPreviewDefault
	}
	return value
}

func cloudAgentDirectorDecode(call cloudAgentCall) (cloudAgentDirectorArgs, error) {
	var args cloudAgentDirectorArgs
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return args, cloudAgentJSONArgumentError(err)
	}
	switch args.Action {
	case "read", "create_scene", "apply_patch", "preview":
	default:
		return args, cloudAgentFieldError("action", "invalid_value", "director.action 只能是 read、create_scene、apply_patch、preview 之一")
	}
	for _, field := range []struct{ name, value, label string }{{"nodeId", args.NodeID, "导演台节点 ID"}, {"sceneId", args.SceneID, "导演场景 ID"}, {"shotId", args.ShotID, "导演镜头 ID"}} {
		if field.value != "" {
			if err := validateCloudAgentID(field.value, field.label, 80); err != nil {
				return args, cloudAgentFieldError(field.name, "invalid_value", cloudAgentSafeToolError(err))
			}
		}
	}
	return args, nil
}

func cloudAgentDirectorToolSchema(readOnly bool) map[string]any {
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "maxLength": 80, "description": description}
	}
	actions := cloudAgentDirectorActions
	if readOnly {
		actions = []string{"read"}
	}
	properties := map[string]any{
		"action":  map[string]any{"type": "string", "enum": actions, "description": "read 只读；其余为写，按权限审批"},
		"nodeId":  str("可选：已绑定场景的导演台节点 ID，可代替 sceneId"),
		"sceneId": str("场景 ID；create_scene 省略时由系统分配"),
		"shotId":  str("可选镜头 ID；preview 默认活动镜头"),
	}
	if !readOnly {
		properties["template"] = map[string]any{"type": "string", "enum": []string{"empty", "monologue", "dialogue", "blocking", "product", "action_chase", "interior", "crowd"}, "description": "create_scene 场景模板"}
		properties["title"] = map[string]any{"type": "string", "maxLength": previsagent.TextLimit, "description": "create_scene 场景与节点标题"}
		properties["patch"] = map[string]any{
			"type": "object", "description": "apply_patch 补丁，只含 operations（1–32 项受限语义操作）",
			"properties":           map[string]any{"operations": map[string]any{"type": "array", "minItems": 1, "maxItems": previsagent.MaxOperations, "items": previsagent.PatchOperationSchema()}},
			"required":             []string{"operations"},
			"additionalProperties": false,
		}
	}
	return properties
}

func cloudAgentDirectorContracts(schema map[string]any) {
	properties, _ := schema["properties"].(map[string]any)
	if _, writable := properties["patch"]; !writable {
		return
	}
	schema["oneOf"] = []map[string]any{
		{"properties": map[string]any{"action": map[string]any{"const": "read"}}},
		{"properties": map[string]any{"action": map[string]any{"const": "create_scene"}}, "required": []string{"template"}},
		{"properties": map[string]any{"action": map[string]any{"const": "apply_patch"}}, "required": []string{"sceneId", "patch"}},
		{"properties": map[string]any{"action": map[string]any{"const": "preview"}}},
	}
}

func cloudAgentDirectorResolveScene(doc map[string]any, args cloudAgentDirectorArgs) (map[string]any, string, error) {
	scenes := creationMaps(doc["previsScenes"])
	sceneID := args.SceneID
	nodeID := args.NodeID
	if nodeID != "" {
		var node map[string]any
		for _, candidate := range creationMaps(doc["nodes"]) {
			if stringValue(candidate["id"]) == nodeID {
				node = candidate
				break
			}
		}
		if node == nil {
			return nil, "", BadAuthRequest("导演台节点不存在或不属于当前画布")
		}
		metadata, _ := node["metadata"].(map[string]any)
		bound := stringValue(metadata["previsSceneId"])
		if bound == "" {
			return nil, "", BadAuthRequest("该节点没有绑定导演场景")
		}
		if sceneID != "" && sceneID != bound {
			return nil, "", cloudAgentFieldError("sceneId", "invalid_value", "sceneId 与 nodeId 绑定的场景不一致")
		}
		sceneID = bound
	}
	if sceneID == "" {
		return nil, "", nil
	}
	scene, ok := previsagent.FindScene(scenes, sceneID)
	if !ok {
		return nil, "", BadAuthRequest("导演场景不存在或不属于当前画布")
	}
	if nodeID == "" {
		nodeID = cloudAgentDirectorBoundNode(doc, sceneID)
	}
	return scene, nodeID, nil
}

func cloudAgentDirectorBoundNode(doc map[string]any, sceneID string) string {
	for _, node := range creationMaps(doc["nodes"]) {
		metadata, _ := node["metadata"].(map[string]any)
		if stringValue(metadata["previsSceneId"]) == sceneID {
			return stringValue(node["id"])
		}
	}
	return ""
}

func (rules *DirectorRules) cloudAgentDirectorRead(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (any, error) {
	args, err := cloudAgentDirectorDecode(call)
	if err != nil {
		return nil, err
	}
	_, doc, err := previsagent.Canvas(repo, userID, canvasID)
	if err != nil {
		return nil, err
	}
	scene, nodeID, err := cloudAgentDirectorResolveScene(doc, args)
	if err != nil {
		return nil, err
	}
	read := cloudAgentCall{ID: call.ID}
	read.Function.Name = cloudAgentDirectorTool
	payload := map[string]any{"includeTransforms": true}
	if scene != nil {
		payload["sceneId"] = stringValue(scene["id"])
		if args.ShotID != "" {
			payload["shotId"] = args.ShotID
		}
	}
	encoded, _ := json.Marshal(payload)
	read.Function.Arguments = string(encoded)
	result, err := rules.adapter.SceneRead(repo, userID, canvasID, previsagent.Call{ID: read.ID, Arguments: read.Function.Arguments})
	if err != nil {
		return nil, err
	}
	fields, _ := result.(map[string]any)
	if fields != nil {
		if nodeID != "" {
			fields["nodeId"] = nodeID
		}
		fields["guidance"] = "安全摘要。修改用 director apply_patch，先用 director action=read 读取场景当前状态；预演用 director preview。路径、运镜和编辑规则按需用本轮原生 read 读取已启用 Skill 的主题文件。"
	}
	return result, nil
}

type cloudAgentDirectorPlan struct {
	Mutation *previsagent.MutationPlan
	Args     cloudAgentDirectorArgs
	NodeID   string
	SceneID  string
	ShotID   string
}

func (rules *DirectorRules) prepareCloudAgentDirectorMutation(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall) (*cloudAgentDirectorPlan, error) {
	args, err := cloudAgentDirectorDecode(call)
	if err != nil {
		return nil, cloudAgentDirectorRepairError(err)
	}
	switch args.Action {
	case "create_scene":
		plan, err := rules.prepareCloudAgentDirectorCreate(repo, userID, canvasID, runID, call, args)
		return plan, cloudAgentDirectorRepairError(err)
	case "apply_patch":
		plan, err := rules.prepareCloudAgentDirectorPatch(repo, userID, canvasID, call, args)
		return plan, cloudAgentDirectorRepairError(err)
	default:
		return nil, BadAuthRequest("director 写入只支持 create_scene 或 apply_patch")
	}
}

func cloudAgentDirectorRepairError(err error) error {
	if err == nil {
		return nil
	}
	var argumentErr *cloudAgentArgumentError
	if errors.As(err, &argumentErr) {
		return err
	}
	var appErr *AppError
	if errors.As(err, &appErr) && appErr != nil && (appErr.Status == 400 || appErr.Status == 422) {
		return NewArgumentError(err)
	}
	return err
}

func (rules *DirectorRules) prepareCloudAgentDirectorCreate(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall, args cloudAgentDirectorArgs) (*cloudAgentDirectorPlan, error) {
	if args.Template == "" {
		return nil, cloudAgentFieldError("template", "required", "create_scene 必须指定 template")
	}
	if len(args.Patch) > 0 || args.ExpectedSceneHash != "" {
		return nil, cloudAgentFieldError("patch", "unexpected_field", "create_scene 不接受 patch 或场景版本字段")
	}
	sceneID := args.SceneID
	if sceneID == "" {
		sceneID = "scene-" + canvasRuleID(userID, runID+":director:"+call.ID)[2:18]
	}
	title := strings.TrimSpace(args.Title)
	if title == "" {
		title = "导演场景"
	}
	canvas, doc, err := previsagent.Canvas(repo, userID, canvasID)
	if err != nil {
		return nil, err
	}
	createArgs, _ := json.Marshal(previsagent.SceneCreateArgs{CanvasSnapshotHash: cloudAgentCanvasHash(doc), SceneID: sceneID, Title: title, TemplateID: args.Template})
	inner := cloudAgentCall{ID: call.ID}
	inner.Function.Name, inner.Function.Arguments = cloudAgentDirectorTool, string(createArgs)
	plan, err := rules.adapter.PrepareSceneCreate(repo, userID, canvasID, previsagent.Call{ID: inner.ID, Arguments: inner.Function.Arguments})
	if err != nil {
		return nil, err
	}
	if plan.Canvas.Revision != canvas.Revision {
		return nil, creationConflict("画布已变化，本次未创建导演场景；请重新读取")
	}
	scene, _ := previsagent.FindScene(creationMaps(plan.Document["previsScenes"]), sceneID)
	nodeID, shotID, err := cloudAgentDirectorEnsureWorkstation(plan.Document, scene, args.NodeID, title)
	if err != nil {
		return nil, err
	}
	plan.AfterSnapshotHash = cloudAgentCanvasHash(plan.Document)
	plan.Operation = "director_create_scene"
	return &cloudAgentDirectorPlan{Mutation: plan, Args: args, NodeID: nodeID, SceneID: sceneID, ShotID: shotID}, nil
}

func (rules *DirectorRules) prepareCloudAgentDirectorPatch(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, args cloudAgentDirectorArgs) (*cloudAgentDirectorPlan, error) {
	if args.Template != "" || args.Title != "" {
		return nil, cloudAgentFieldError("template", "unexpected_field", "apply_patch 不接受 template 或 title")
	}
	if len(args.Patch) == 0 {
		return nil, cloudAgentFieldError("patch", "required", "apply_patch 必须提供 patch.operations")
	}
	var patch struct {
		Operations json.RawMessage `json:"operations"`
	}
	if err := agenttool.DecodeJSONObject(string(args.Patch), &patch); err != nil {
		return nil, cloudAgentFieldError("patch", "invalid_value", "patch 只能包含 operations 数组")
	}
	_, doc, err := previsagent.Canvas(repo, userID, canvasID)
	if err != nil {
		return nil, err
	}
	scene, nodeID, err := cloudAgentDirectorResolveScene(doc, args)
	if err != nil {
		return nil, err
	}
	if scene == nil {
		return nil, cloudAgentFieldError("sceneId", "required", "apply_patch 必须指定 sceneId 或已绑定场景的 nodeId")
	}
	sceneID := stringValue(scene["id"])
	if args.ExpectedSceneHash == "" {
		return nil, cloudAgentFieldError("target", "reread_required", cloudAgentRereadTargetMessage)
	}
	encoded, _ := json.Marshal(map[string]any{"snapshotHash": args.ExpectedSceneHash, "sceneId": sceneID, "operations": patch.Operations})
	inner := cloudAgentCall{ID: call.ID}
	inner.Function.Name, inner.Function.Arguments = cloudAgentDirectorTool, string(encoded)
	plan, err := rules.adapter.PrepareApplyPatch(repo, userID, canvasID, previsagent.Call{ID: inner.ID, Arguments: inner.Function.Arguments})
	if err != nil {
		var fieldErr *cloudAgentFieldArgumentError
		if errors.As(err, &fieldErr) && fieldErr.Field == "snapshotHash" {
			return nil, creationConflict("导演场景已变化，本次未写入；请重新读取后重试")
		}
		return nil, err
	}
	plan.Operation = "director_apply_patch"
	updated, _ := previsagent.FindScene(creationMaps(plan.Document["previsScenes"]), sceneID)
	shotID := args.ShotID
	if shotID == "" {
		shotID = stringValue(updated["activeShotId"])
	}
	return &cloudAgentDirectorPlan{Mutation: plan, Args: args, NodeID: nodeID, SceneID: sceneID, ShotID: shotID}, nil
}

func cloudAgentDirectorEnsureWorkstation(doc map[string]any, scene map[string]any, requestedNodeID, title string) (string, string, error) {
	sceneID := stringValue(scene["id"])
	shotID := stringValue(scene["activeShotId"])
	nodes := creationMaps(doc["nodes"])
	if existing := cloudAgentDirectorBoundNode(doc, sceneID); existing != "" {
		return existing, shotID, nil
	}
	nodeID := requestedNodeID
	if nodeID == "" {
		nodeID = "previs-" + sceneID
		if utf8.RuneCountInString(nodeID) > 80 {
			nodeID = "previs-" + creationHash(map[string]any{"sceneId": sceneID})[:40]
		}
	}
	for _, node := range nodes {
		if stringValue(node["id"]) == nodeID {
			return "", "", BadAuthRequest("导演台节点 ID 已被占用")
		}
	}
	shotIndex := 1
	for _, node := range nodes {
		metadata, _ := node["metadata"].(map[string]any)
		if stringValue(metadata["workflowKind"]) == "shot" {
			shotIndex = int(math.Max(float64(shotIndex), previs.NumberValue(metadata["shotIndex"], 0)+1))
		}
	}
	x, y := cloudAgentDirectorWorkstationPosition(nodes)
	width, height := cloudAgentDirectorWorkstationW, cloudAgentDirectorWorkstationH
	op := canvasRuleCreateNode{Type: "add_node", ID: nodeID, NodeType: "video", Title: title, X: &x, Y: &y, Width: &width, Height: &height, Metadata: map[string]any{
		"content": "", "status": "idle", "workflowKind": "shot", "workflowTitle": title, "shotIndex": float64(shotIndex),
		"generationMode": "video", "videoEditOperation": "text_to_video", "composerContent": "",
		"previsSceneId": sceneID, "previsShotId": shotID,
	}}
	doc["nodes"] = append(nodes, creationAddedNode(op))
	return nodeID, shotID, nil
}

func cloudAgentDirectorWorkstationPosition(nodes []map[string]any) (float64, float64) {
	right, y := math.Inf(-1), 80.0
	for _, node := range nodes {
		position, _ := node["position"].(map[string]any)
		x := previs.NumberValue(position["x"], 0)
		if edge := x + previs.NumberValue(node["width"], 340); edge > right {
			right, y = edge, math.Max(80, previs.NumberValue(position["y"], 80))
		}
	}
	if math.IsInf(right, -1) {
		return 80, 80
	}
	return math.Max(80, right+80), y
}

func cloudAgentDirectorApprovalPreview(plan *cloudAgentDirectorPlan) cloudAgentApprovalPreview {
	preview := plan.Mutation.Preview
	preview.Kind = "director"
	preview.Title = "确认导演台修改"
	preview.Description = strings.Replace(preview.Description, "批准后才会写入当前画布。", "批准后会打开导演台并写入当前画布。", 1)
	return preview
}

func (rules *DirectorRules) applyCloudAgentDirectorMutation(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall, writer DocumentWriter, recorder cloudAgentMutationRecorder) (*cloudAgentDirectorPlan, any, error) {
	var committedPlan *cloudAgentDirectorPlan
	var result map[string]any
	err := repo.CanvasAtomicWrite(context.Background(), userID, canvasID, func(tx *repository.Repository) error {
		plan, err := rules.prepareCloudAgentDirectorMutation(tx, userID, canvasID, runID, call)
		if err != nil {
			return err
		}
		mutation := plan.Mutation
		beforeRevision := mutation.Canvas.Revision
		if err := saveCanvasRuleDocument(writer, tx, mutation.Canvas, mutation.Document); err != nil {
			return err
		}
		if recorder != nil {
			preview := cloudAgentDirectorApprovalPreview(plan)
			if err := recorder(tx, cloudAgentMutationInput{UserID: userID, CanvasID: canvasID, StepID: call.ID, Operation: mutation.Operation, BeforeRevision: beforeRevision, AfterRevision: mutation.Canvas.Revision, BeforeJSON: mutation.BeforeJSON, Preview: &preview}); err != nil {
				return err
			}
		}
		result = map[string]any{
			"action": plan.Args.Action, "canvasId": canvasID, "nodeId": plan.NodeID, "sceneId": plan.SceneID, "shotId": plan.ShotID,
			"revision":  mutation.Canvas.Revision,
			"committed": true, "directorOpened": true, "summary": cloudAgentDirectorApprovalPreview(plan).Description,
		}
		if scene, ok := previsagent.FindScene(creationMaps(mutation.Document["previsScenes"]), plan.SceneID); ok {
			result["sceneHash"] = creationHash(scene)
			if reviews := previsagent.ShotReviews(scene); len(reviews) > 0 {
				result["review"] = reviews
				result["reviewGuide"] = previsagent.ReviewGuide
			}
		}
		committedPlan = plan
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return committedPlan, result, nil
}

func cloudAgentDirectorOpenPayload(canvasID, nodeID, sceneID, shotID, action, requestID string) map[string]any {
	payload := map[string]any{"canvasId": canvasID, "nodeId": nodeID, "sceneId": sceneID, "action": action}
	if shotID != "" {
		payload["shotId"] = shotID
	}
	if requestID != "" {
		payload["requestId"] = requestID
	}
	return payload
}
