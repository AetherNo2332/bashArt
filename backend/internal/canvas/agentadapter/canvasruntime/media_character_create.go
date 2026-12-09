package canvasruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	projectagent "yingce/backend/internal/project/agentadapter"

	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/repository"
)

const (
	cloudAgentCharacterNodeWidth  = 264.0
	cloudAgentCharacterNodeHeight = 352.0
)

// cloudAgentCharacterDefinitionArgs 是 Agent 可写的角色设定字段；未声明的字段会被拒绝。
type cloudAgentCharacterDefinitionArgs = projectagent.DefinitionArgs

type cloudAgentCharacterCreateArgs struct {
	NodeID                string                            `json:"nodeId"`
	Name                  string                            `json:"name"`
	ImageNodeID           string                            `json:"imageNodeId"`
	PrimaryImageNodeID    string                            `json:"primaryImageNodeId"`
	TurnaroundImageNodeID string                            `json:"turnaroundImageNodeId"`
	AudioNodeID           string                            `json:"audioNodeId"`
	Definition            cloudAgentCharacterDefinitionArgs `json:"definition"`
	X                     *float64                          `json:"x"`
	Y                     *float64                          `json:"y"`
}

type cloudAgentCharacterCreatePlan struct {
	Args            cloudAgentCharacterCreateArgs
	Definition      map[string]any
	ImageResourceID string
	Representations []projectagent.CharacterRepresentationInput
	AudioResourceID string
	VoiceName       string
	Position        layout.Position
	Preview         cloudAgentApprovalPreview
}

// cloudAgentCharacterMediaResource 从画布节点取已上传且就绪的账号资源；只接受真实节点，不接受 URL。
func cloudAgentCharacterMediaResource(repo *repository.Repository, userID string, nodes map[string]map[string]any, nodeID, kind, label string, host MediaCharacterHost) (string, map[string]any, error) {
	node := nodes[nodeID]
	if node == nil || stringValue(node["type"]) != kind {
		return "", nil, BadAuthRequest(label + "节点不在当前画布或类型不对")
	}
	meta, _ := node["metadata"].(map[string]any)
	key := stringValue(meta["storageKey"])
	if !strings.HasPrefix(key, "resource:") {
		return "", nil, BadAuthRequest(label + "尚未保存到账号资源库，不能用于角色卡")
	}
	resource, err := repo.ResourceForUser(userID, strings.TrimPrefix(key, "resource:"))
	if err != nil || resource == nil || resource.Kind != kind || resource.Status != "ready" {
		return "", nil, BadAuthRequest(label + "资源不存在、未就绪或类型不匹配")
	}
	if kind == "audio" && !host.VoiceSampleSupported(resource.MimeType) {
		return "", nil, BadAuthRequest("声音音频格式不支持：请使用 MP3、WAV、M4A/AAC、FLAC、OGG/Opus 或 WebM")
	}
	return resource.ID, node, nil
}

func prepareCloudAgentCharacterCreate(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, host MediaCharacterHost) (*cloudAgentCharacterCreatePlan, error) {
	var args cloudAgentCharacterCreateArgs
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && typeErr.Field != "" {
			return nil, cloudAgentFieldError(typeErr.Field, "type_mismatch", fmt.Sprintf("创建角色卡参数 %s 类型错误，需要 %s", typeErr.Field, typeErr.Type))
		}
		return nil, cloudAgentJSONArgumentError(err)
	}
	if args.NodeID == "" {
		args.NodeID = canvasRuleID(userID, "character:"+canvasID+":"+call.ID)
	}
	if err := validateCloudAgentID(args.NodeID, "角色卡节点ID", 80); err != nil {
		return nil, NewArgumentError(err)
	}
	name, err := projectagent.Text(args.Name, 80)
	if err != nil || name == "" {
		return nil, NewArgumentError(BadAuthRequest("角色名不能为空且不超过 80 字"))
	}
	if args.ImageNodeID != "" && (args.PrimaryImageNodeID != "" || args.TurnaroundImageNodeID != "") {
		return nil, cloudAgentFieldError("imageNodeId", "unexpected_field", "单图模式与分别指定主图/三视图不能混用")
	}
	primaryID := mediaFirstNonEmpty(args.PrimaryImageNodeID, args.ImageNodeID, args.TurnaroundImageNodeID)
	turnaroundID := mediaFirstNonEmpty(args.TurnaroundImageNodeID, args.ImageNodeID, args.PrimaryImageNodeID)
	if primaryID == "" {
		return nil, cloudAgentFieldError("imageNodeId", "required", "先指定一张就绪形象图片，或分别提供主图和三视图")
	}
	definitionRaw, err := args.Definition.Normalized()
	definition := mediaObject(definitionRaw)
	if err != nil {
		return nil, NewArgumentError(err)
	}
	_, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return nil, err
	}
	if nodes[args.NodeID] != nil {
		return nil, NewArgumentError(BadAuthRequest("角色卡节点ID已存在，请换一个新ID"))
	}
	plan := &cloudAgentCharacterCreatePlan{Args: args, Definition: definition}
	plan.Args.Name = name
	imageID, imageNode, err := cloudAgentCharacterMediaResource(repo, userID, nodes, turnaroundID, "image", "三视图图片", host)
	if err != nil {
		return nil, err
	}
	plan.ImageResourceID = imageID
	primaryResource, primaryNode, err := cloudAgentCharacterMediaResource(repo, userID, nodes, primaryID, "image", "定妆主图", host)
	if err != nil {
		return nil, err
	}
	plan.Args.ImageNodeID = turnaroundID
	primaryOrigin := map[string]any{"source": "canvas-node", "sourceCanvasId": canvasID, "sourceNodeId": primaryID}
	turnaroundOrigin := map[string]any{"source": "canvas-node", "sourceCanvasId": canvasID, "sourceNodeId": turnaroundID}
	if primaryID == turnaroundID {
		if args.PrimaryImageNodeID != "" && args.TurnaroundImageNodeID == "" {
			turnaroundOrigin["reusedFromRole"] = "primary"
		} else {
			primaryOrigin["reusedFromRole"] = "turnaround_sheet"
		}
	}
	plan.Representations = []projectagent.CharacterRepresentationInput{{Role: "primary", ResourceID: primaryResource, Metadata: mediaRaw(primaryOrigin)}, {Role: "turnaround_sheet", ResourceID: imageID, Metadata: mediaRaw(turnaroundOrigin)}}
	details := []string{"定妆主图：《" + cloudAgentApprovalNodeTitle(primaryNode, "图片") + "》", "三视图：《" + cloudAgentApprovalNodeTitle(imageNode, "图片") + "》"}
	if primaryID == turnaroundID {
		details = append(details, "主图与三视图复用同一图片，两个用途保留各自角色")
	}
	if args.AudioNodeID != "" {
		audioID, audioNode, err := cloudAgentCharacterMediaResource(repo, userID, nodes, args.AudioNodeID, "audio", "声音音频", host)
		if err != nil {
			return nil, err
		}
		plan.AudioResourceID = audioID
		plan.VoiceName = truncateRunes(strings.TrimSpace(stringValue(audioNode["title"])), 160)
		details = append(details, "声音：《"+cloudAgentApprovalNodeTitle(audioNode, "音频")+"》")
	}
	if len(definition) > 1 {
		details = append(details, fmt.Sprintf("设定 %d 项", len(definition)-1))
	}
	// 显式坐标按原样使用；否则落在形象图片右侧的空位，不叠在已有节点上。
	if args.X != nil && args.Y != nil {
		plan.Position = layout.Position{X: *args.X, Y: *args.Y}
	} else {
		occupied := layout.ParseDocument(doc).Nodes()
		var preferred *layout.Position
		if image, ok := mediaFindLayoutNode(occupied, turnaroundID); ok {
			preferred = &layout.Position{X: image.X + image.Width + layout.PlacementGap, Y: image.Y}
		}
		plan.Position = layout.FreeSlot(cloudAgentCharacterNodeWidth, cloudAgentCharacterNodeHeight, "text", occupied, preferred, layout.PlacementGap)
	}
	withAudio := ""
	if plan.AudioResourceID != "" {
		withAudio = "和音频"
	}
	plan.Preview = cloudAgentApprovalPreview{
		Kind: "canvas_mutation", Title: "确认创建角色卡",
		Description: fmt.Sprintf("Agent 准备把画布上的图片%s打包为角色卡《%s》：写入账号角色库并在画布放置角色卡节点。批准后才会执行。", withAudio, name),
		Items:       []cloudAgentApprovalPreviewItem{{Operation: "create_character", NodeID: args.NodeID, NodeTitle: name, NodeType: "character", NodeTypeLabel: "角色卡", Details: details, Summary: fmt.Sprintf("创建角色卡《%s》", name)}},
	}
	return plan, nil
}

// applyCloudAgentCharacterCreate 在 Agent 检查点事务里建角色资产并放置角色卡节点；任一步失败整体回滚。
func applyCloudAgentCharacterCreate(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, writer DocumentWriter, host MediaCharacterHost, recorder ...cloudAgentMutationRecorder) (any, error) {
	var out any
	err := repo.CanvasAtomicWrite(context.Background(), userID, canvasID, func(tx *repository.Repository) error {
		plan, err := prepareCloudAgentCharacterCreate(tx, userID, canvasID, call, host)
		if err != nil {
			return err
		}
		created, err := host.Create(tx, userID, projectagent.CreateRequest{
			Name: plan.Args.Name, Definition: mediaRaw(plan.Definition), Representations: plan.Representations,
			AudioResourceID: plan.AudioResourceID, VoiceName: plan.VoiceName,
		})
		if err != nil {
			return err
		}
		canvas, doc, beforeJSON, err := canvasDocumentMapWithJSON(tx, userID, canvasID)
		if err != nil {
			return err
		}
		beforeRevision := canvas.Revision
		card := created.Character
		meta := map[string]any{
			"workflowKind": "character", "characterAssetId": created.AssetID, "assetId": created.AssetID,
			"characterVersionId": card.VersionID, "characterVersionPolicy": "current",
			"characterName": plan.Args.Name, "characterPrompt": projectagent.ReferencePrompt(plan.Args.Name, mediaRaw(plan.Definition)),
			"characterAliases": plan.Definition["aliases"], "characterDefinition": plan.Definition,
			"characterVisualStatus": card.VisualStatus, "characterVoiceStatus": card.VoiceStatus,
			"status": "success", "fontSize": float64(14),
		}
		if card.Voice != nil {
			meta["characterVoiceName"] = card.Voice.Profile.Name
		}
		node := map[string]any{
			"id": plan.Args.NodeID, "type": "text", "title": plan.Args.Name,
			"position": map[string]any{"x": plan.Position.X, "y": plan.Position.Y},
			"width":    cloudAgentCharacterNodeWidth, "height": cloudAgentCharacterNodeHeight, "metadata": meta,
		}
		doc["nodes"] = append(creationMaps(doc["nodes"]), node)
		if err := saveMediaDocument(writer, tx, canvas, doc); err != nil {
			return err
		}
		if len(recorder) > 0 && recorder[0] != nil {
			if err := recorder[0](tx, cloudAgentMutationInput{UserID: userID, CanvasID: canvasID, StepID: call.ID, Operation: call.Function.Name, BeforeRevision: beforeRevision, AfterRevision: canvas.Revision, BeforeJSON: beforeJSON, Preview: &plan.Preview}); err != nil {
				return err
			}
		}
		out = map[string]any{
			"canvasId": canvasID, "nodeId": plan.Args.NodeID, "characterAssetId": created.AssetID, "versionId": card.VersionID,
			"visualStatus": card.VisualStatus, "voiceStatus": card.VoiceStatus, "snapshotHash": cloudAgentCanvasHash(doc),
			"summary": plan.Preview.Items[0].Summary,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func mediaFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
