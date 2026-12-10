package canvasruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var (
	cloudAgentArrangeModeLabel  = agentadapter.ArrangeModeLabel
	cloudAgentArrangeAlignLabel = agentadapter.ArrangeAlignLabel
)

func cloudAgentArrangeMode(value string) (layout.Mode, error) {
	mode, err := agentadapter.ArrangeMode(value)
	return mode, canvasCommandCompatError(err)
}

func cloudAgentArrangeAlign(value string) (layout.AlignMode, error) {
	align, err := agentadapter.ArrangeAlign(value)
	return align, canvasCommandCompatError(err)
}

type cloudAgentArrangeGroup struct {
	Label   string   `json:"label,omitempty"`
	NodeIDs []string `json:"nodeIds"`
	Mode    string   `json:"mode,omitempty"`
}

type cloudAgentArrangeArgs struct {
	SnapshotHash string                   `json:"snapshotHash"`
	NodeIDs      []string                 `json:"nodeIds,omitempty"`
	Mode         string                   `json:"mode,omitempty"`
	Groups       []cloudAgentArrangeGroup `json:"groups,omitempty"`
	Align        string                   `json:"align,omitempty"`
	Gap          float64                  `json:"gap,omitempty"`
	DryRun       bool                     `json:"dryRun,omitempty"`
}

type cloudAgentArrangeMove struct {
	ID    string
	Title string
	From  layout.Position
	To    layout.Position
}

type cloudAgentArrangePlan struct {
	Args       cloudAgentArrangeArgs
	Canvas     *model.CanvasProject
	Document   map[string]any
	Positions  map[string]layout.Position
	Moves      []cloudAgentArrangeMove
	Skipped    []string
	BandLabels []string
	Preview    cloudAgentApprovalPreview
	BeforeHash string
	Mode       layout.Mode
}

func cloudAgentLayoutLane(nodeType string) (string, bool) {
	return layout.Lane(nodeType)
}

func cloudAgentLayoutNodes(doc map[string]any) []layout.Node {
	return layout.ParseDocument(doc).Nodes()
}

func cloudAgentArrangeScope(doc map[string]any, args cloudAgentArrangeArgs) ([]layout.Node, []string, error) {
	groups := make([][]string, 0, len(args.Groups))
	for _, group := range args.Groups {
		groups = append(groups, group.NodeIDs)
	}
	selected, skipped, err := layout.ParseDocument(doc).Select(args.NodeIDs, groups)
	if err != nil {
		var missing *layout.NodeNotFoundError
		if errors.As(err, &missing) {
			return nil, nil, cloudAgentFieldError("nodeIds", "invalid_value", err.Error())
		}
		return nil, nil, err
	}
	return selected, skipped, nil
}

func cloudAgentArrangePositions(doc map[string]any, args cloudAgentArrangeArgs, selected []layout.Node) (map[string]layout.Position, []string, layout.Mode, error) {
	mode, err := cloudAgentArrangeMode(args.Mode)
	if err != nil {
		return nil, nil, "", err
	}
	align, err := cloudAgentArrangeAlign(args.Align)
	if err != nil {
		return nil, nil, "", err
	}
	groups := make([]layout.ArrangeGroup, 0, len(args.Groups))
	selectedIDs := make(map[string]bool, len(selected))
	for _, node := range selected {
		selectedIDs[node.ID] = true
	}
	for _, group := range args.Groups {
		hasMember := false
		for _, id := range group.NodeIDs {
			if selectedIDs[strings.TrimSpace(id)] {
				hasMember = true
				break
			}
		}
		if !hasMember {
			continue
		}
		groupMode, err := cloudAgentArrangeMode(group.Mode)
		if err != nil {
			return nil, nil, "", err
		}
		groups = append(groups, layout.ArrangeGroup{Label: group.Label, NodeIDs: group.NodeIDs, Mode: groupMode})
	}
	if len(args.Groups) > 0 && len(groups) == 0 {
		return nil, nil, "", cloudAgentFieldError("groups", "invalid_value", "分组里没有可整理的节点")
	}
	result, err := layout.ParseDocument(doc).Arrange(selected, layout.ArrangeOptions{Groups: groups, Mode: mode, Align: align, Gap: args.Gap})
	if err != nil {
		if errors.Is(err, layout.ErrEmptyGroups) {
			return nil, nil, "", cloudAgentFieldError("groups", "invalid_value", err.Error())
		}
		return nil, nil, "", err
	}
	return result.Positions, result.Labels, mode, nil
}

func prepareCloudAgentArrangeNodes(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentArrangePlan, error) {
	var args cloudAgentArrangeArgs
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if strings.TrimSpace(args.SnapshotHash) == "" {
		return nil, cloudAgentFieldError("snapshotHash", "required", "整理节点需要先读取画布并传入 snapshotHash")
	}
	if len(args.Groups) > cloudAgentArrangeMaxGroups {
		return nil, cloudAgentFieldError("groups", "item_count", fmt.Sprintf("一次最多分成 %d 组", cloudAgentArrangeMaxGroups))
	}
	if args.Gap < 0 || args.Gap > cloudAgentArrangeMaxGap {
		return nil, cloudAgentFieldError("gap", "invalid_value", fmt.Sprintf("组间距必须在 0 到 %d 之间", cloudAgentArrangeMaxGap))
	}
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	beforeHash := cloudAgentCanvasHash(doc)
	if beforeHash != strings.TrimSpace(args.SnapshotHash) {
		// 与 canvas_apply_ops 同一写法：过期快照既要按上游口径归类成字段错误（模型据此知道
		// 是 snapshotHash 过期），又要保留 errCloudAgentSnapshotConflict 让我方运行期走
		// "重新读取画布再申请审批"的可恢复分支，而不是被当成准入失败判死整轮。
		return nil, NewFieldArgumentError(NewArgumentError(cloudAgentSnapshotConflictError("画布已变化，本次未整理；请重新读取并重新申请审批")), "snapshotHash", "stale_snapshot")
	}
	selected, skipped, err := cloudAgentArrangeScope(doc, args)
	if err != nil {
		return nil, err
	}
	if len(selected) < 2 {
		return nil, cloudAgentFieldError("nodeIds", "invalid_value", "可整理的节点少于两个；单个节点请直接用 update_node 指定坐标")
	}
	if len(selected) > cloudAgentArrangeMaxNodes {
		return nil, cloudAgentFieldError("nodeIds", "item_count", fmt.Sprintf("一次最多整理 %d 个节点，请分批或用 nodeIds 指定范围", cloudAgentArrangeMaxNodes))
	}
	positions, labels, mode, err := cloudAgentArrangePositions(doc, args, selected)
	if err != nil {
		return nil, err
	}

	moves := make([]cloudAgentArrangeMove, 0, len(positions))
	for _, node := range selected {
		position, ok := positions[node.ID]
		if !ok {
			continue
		}
		if math.Abs(position.X-node.X) < 0.01 && math.Abs(position.Y-node.Y) < 0.01 {
			continue
		}
		moves = append(moves, cloudAgentArrangeMove{ID: node.ID, From: layout.Position{X: node.X, Y: node.Y}, To: position})
	}
	plan := &cloudAgentArrangePlan{
		Args: args, Canvas: canvas, Document: doc, Positions: positions,
		Skipped: skipped, BandLabels: labels, BeforeHash: beforeHash, Mode: mode,
	}
	if len(moves) == 0 {
		return plan, nil
	}
	titles := cloudAgentLayoutTitles(doc)
	for _, move := range moves {
		move.Title = titles[move.ID]
		plan.Moves = append(plan.Moves, move)
	}
	plan.Preview = cloudAgentArrangePreview(doc, plan)
	return plan, nil
}

func cloudAgentLayoutTitles(doc map[string]any) map[string]string {
	titles := map[string]string{}
	for _, node := range creationMaps(doc["nodes"]) {
		id := stringValue(node["id"])
		if id == "" {
			continue
		}
		title := strings.TrimSpace(stringValue(node["title"]))
		if title == "" {
			if capability, ok := cloudAgentNodeCapabilityForType(stringValue(node["type"])); ok {
				title = capability.Label
			}
		}
		titles[id] = truncateRunes(title, 60)
	}
	return titles
}

func cloudAgentArrangePreview(doc map[string]any, plan *cloudAgentArrangePlan) cloudAgentApprovalPreview {
	modeLabel := cloudAgentArrangeModeLabel(plan.Mode)
	headline := fmt.Sprintf("整理 %d 个节点的位置（%s）", len(plan.Moves), modeLabel)
	if len(plan.BandLabels) > 0 {
		headline = fmt.Sprintf("把 %d 个节点归入 %d 组并整理位置", len(plan.Moves), len(plan.BandLabels))
	}
	if alignLabel := cloudAgentArrangeAlignLabel(layout.AlignMode(strings.ToLower(strings.TrimSpace(plan.Args.Align)))); alignLabel != "" {
		headline += "，" + alignLabel
	}
	details := make([]string, 0, 6)
	if len(plan.BandLabels) > 0 {
		details = append(details, "分组："+strings.Join(plan.BandLabels, " / "))
	}
	details = append(details, fmt.Sprintf("移动 %d 个节点（上限 %d）", len(plan.Moves), cloudAgentArrangeMaxNodes))
	for index, move := range plan.Moves {
		if index == 6 {
			details = append(details, fmt.Sprintf("等共 %d 个节点", len(plan.Moves)))
			break
		}
		details = append(details, fmt.Sprintf("%s → (%g, %g)", move.Title, move.To.X, move.To.Y))
	}
	if len(plan.Skipped) > 0 {
		details = append(details, fmt.Sprintf("%d 个锁定/容器/隐藏节点保持不动", len(plan.Skipped)))
	}
	return cloudAgentApprovalPreview{
		Kind:        "arrange_nodes",
		Title:       "整理节点位置",
		Description: headline + "；只调整坐标，不改内容、不建连线、不改层级。",
		Items: []cloudAgentApprovalPreviewItem{{
			Operation: "arrange_nodes",
			Summary:   headline,
			Details:   details,
		}},
	}
}

func applyCloudAgentArrangeNodes(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, writer DocumentWriter, recorder ...cloudAgentMutationRecorder) (any, error) {
	var out any
	err := repo.CanvasAtomicWrite(context.Background(), userID, canvasID, func(tx *repository.Repository) error {
		plan, err := prepareCloudAgentArrangeNodes(tx, userID, canvasID, call)
		if err != nil {
			return err
		}
		if len(plan.Moves) == 0 {
			out = map[string]any{
				"canvasId": canvasID, "snapshotHash": plan.BeforeHash, "moved": 0,
				"summary": "节点位置已经是整理后的结果，本次没有改动",
			}
			return nil
		}
		if plan.Args.DryRun {
			ids := make([]string, 0, len(plan.Moves))
			for _, move := range plan.Moves {
				ids = append(ids, move.ID)
			}
			out = map[string]any{
				"canvasId": canvasID, "snapshotHash": plan.BeforeHash, "moved": 0, "wouldMove": len(ids),
				"nodeIds": ids, "summary": fmt.Sprintf("预演：将移动 %d 个节点，未写入画布", len(ids)),
			}
			return nil
		}
		beforeRaw, err := json.Marshal(plan.Document)
		if err != nil {
			return err
		}
		beforeRevision := plan.Canvas.Revision
		if err := cloudAgentApplyArrangePositions(plan); err != nil {
			return err
		}
		if err := saveCanvasRuleDocument(writer, tx, plan.Canvas, plan.Document); err != nil {
			return err
		}
		if len(recorder) > 0 && recorder[0] != nil {
			if err := recorder[0](tx, cloudAgentMutationInput{
				UserID: userID, CanvasID: canvasID, StepID: call.ID, Operation: "canvas_arrange_nodes",
				BeforeRevision: beforeRevision, AfterRevision: plan.Canvas.Revision,
				BeforeJSON: string(beforeRaw), Preview: &plan.Preview,
			}); err != nil {
				return err
			}
		}
		ids := make([]string, 0, len(plan.Moves))
		for _, move := range plan.Moves {
			ids = append(ids, move.ID)
		}
		out = map[string]any{
			"canvasId": canvasID, "snapshotHash": cloudAgentCanvasHash(plan.Document),
			"beforeSnapshotHash": plan.BeforeHash, "moved": len(plan.Moves), "nodeIds": ids,
			"groups": plan.BandLabels, "skipped": plan.Skipped,
			"summary": fmt.Sprintf("已整理 %d 个节点的位置（%s）", len(plan.Moves), cloudAgentArrangeModeLabel(plan.Mode)),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func cloudAgentApplyArrangePositions(plan *cloudAgentArrangePlan) error {
	layout.ParseDocument(plan.Document).ApplyPositions(plan.Positions)
	return nil
}

func cloudAgentArrangeAddNodePosition(doc map[string]any, pending []layout.Node, op agentCanvasOp, hint *layout.Position) (layout.Position, bool) {
	width, height := cloudAgentAddedNodeSize(op.NodeType)
	return layout.ParseDocument(doc).PlaceNode(pending, op.NodeType, width, height, hint)
}

func findLayoutNode(nodes []layout.Node, id string) (layout.Node, bool) {
	return layout.FindNode(nodes, id)
}

func cloudAgentAddedNodeSize(nodeType string) (float64, float64) {
	if capability, ok := cloudAgentNodeCapabilityForType(nodeType); ok {
		return capability.DefaultWidth, capability.DefaultHeight
	}
	return 340, 240
}
