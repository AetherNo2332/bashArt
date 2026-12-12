package runops

import (
	agentread "yingce/backend/internal/agent/read"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

type CanvasStateReadArgs struct {
	View             string   `json:"view"`
	Connections      string   `json:"connections"`
	Offset           int      `json:"offset"`
	ConnectionOffset int      `json:"connectionOffset"`
	NodeIDs          []string `json:"nodeIds"`
	FocusNodeIDs     []string `json:"focusNodeIds"`
	Depth            *int     `json:"depth"`
	IncludeRelated   *bool    `json:"includeRelated"`
	StoryboardOffset int      `json:"storyboardOffset"`
}

func CanvasStateDepth(args CanvasStateReadArgs) (int, bool, error) {
	depth := 0
	if args.Depth != nil {
		depth = *args.Depth
	}
	if len(args.FocusNodeIDs) > 0 && args.Depth == nil {
		depth = 1
	}
	if err := agentread.ValidateOffsets(args.Offset, args.ConnectionOffset, args.StoryboardOffset); err != nil {
		return 0, false, canvasruntime.NewArgumentError(kernel.BadAuthRequest("画布读取参数无效：offset、connectionOffset、storyboardOffset 必须是非负整数"))
	}
	if len(args.NodeIDs) > 8 || len(args.FocusNodeIDs) > 8 {
		return 0, false, canvasruntime.NewArgumentError(kernel.BadAuthRequest("画布读取参数无效：nodeIds 与 focusNodeIds 最多包含8个节点ID"))
	}
	if len(args.NodeIDs) > 0 && len(args.FocusNodeIDs) > 0 {
		return 0, false, canvasruntime.NewArgumentError(kernel.BadAuthRequest("画布读取参数无效：nodeIds 与 focusNodeIds 互斥"))
	}
	if depth < 0 || depth > 3 {
		return 0, false, canvasruntime.NewArgumentError(kernel.BadAuthRequest("画布读取参数无效：depth 必须是0到3"))
	}
	if len(args.FocusNodeIDs) == 0 && args.Depth != nil {
		return 0, false, canvasruntime.NewArgumentError(kernel.BadAuthRequest("画布读取参数无效：depth 只能与 focusNodeIds 一起使用"))
	}
	includeRelated := args.IncludeRelated != nil && *args.IncludeRelated
	if includeRelated && len(args.FocusNodeIDs) == 0 {
		return 0, false, canvasruntime.NewArgumentError(kernel.BadAuthRequest("画布读取参数无效：includeRelated 只能与 focusNodeIds 一起使用"))
	}
	if includeRelated && args.Depth != nil {
		return 0, false, canvasruntime.NewArgumentError(kernel.BadAuthRequest("画布读取参数无效：includeRelated 与 depth 不能同时使用"))
	}
	return depth, includeRelated, nil
}
