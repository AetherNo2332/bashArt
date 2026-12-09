package app

import (
	"strconv"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"

	"yingce/backend/internal/repository"
)

// cloudAgentModelIntentArgs 是 model_list 的单意图入参。规格字段与生成入口同名同义：
// 查询只把用户意图归一成与提交相同的 ModelRequestIntent，不另造一套映射。
type cloudAgentModelIntentArgs struct {
	Mode               string   `json:"mode"`
	ReferenceNodeIDs   []string `json:"referenceNodeIds"`
	StoryboardNodeID   string   `json:"storyboardNodeId"`
	StoryboardRowID    string   `json:"storyboardRowId"`
	StoryboardRowIDs   []string `json:"storyboardRowIds"`
	Size               string   `json:"size"`
	Quality            string   `json:"quality"`
	ImageResolution    string   `json:"imageResolution"`
	ImageParameters    string   `json:"imageParameters"`
	DurationSeconds    int      `json:"durationSeconds"`
	VideoGenerateAudio *bool    `json:"videoGenerateAudio"`
	View               string   `json:"view"`
	Offset             int      `json:"offset"`
	Limit              int      `json:"limit"`
	DetailSelectionIDs []string `json:"detailSelectionIds"`
}

// cloudAgentModelIntentSpecs 是只由调用方显式给出的规格，用于区分显式意图与模型默认值。
func cloudAgentModelIntentSpecs(a cloudAgentModelIntentArgs) map[string]any {
	specs := map[string]any{}
	if value := strings.TrimSpace(a.Size); value != "" {
		specs["size"] = value
	}
	if value := strings.TrimSpace(a.Quality); value != "" {
		specs["quality"] = value
	}
	if value := strings.TrimSpace(a.ImageResolution); value != "" {
		specs["imageResolution"] = value
	}
	if value := strings.TrimSpace(a.ImageParameters); value != "" {
		specs["imageParameters"] = value
	}
	if a.DurationSeconds > 0 {
		specs["durationSeconds"] = a.DurationSeconds
	}
	if a.VideoGenerateAudio != nil {
		specs["videoGenerateAudio"] = *a.VideoGenerateAudio
	}
	return specs
}

// cloudAgentModelIntent 保留两返回值的既有调用面；新查询用 cloudAgentModelIntentWithSpecs
// 同时拿到显式规格，以区分“用户明确选择”和“模型默认值”。
func (s *Service) cloudAgentModelIntent(userID, canvasID, arguments string) (*logicalmodel.Intent, error) {
	intent, _, err := s.cloudAgentModelIntentWithSpecs(userID, canvasID, arguments)
	return intent, err
}

// cloudAgentModelIntentWithSpecs 把入参归一成路由意图；真实引用、规格与真实时长都在
// 这里解析，模型给的数量不能替代画布事实。
func (s *Service) cloudAgentModelIntentWithSpecs(userID, canvasID, arguments string) (*logicalmodel.Intent, cloudAgentModelIntentArgs, error) {
	var a cloudAgentModelIntentArgs
	if err := agenttool.DecodeJSONObject(arguments, &a); err != nil {
		return nil, a, cloudAgentJSONArgumentError(err)
	}
	if a.Mode == "" && len(a.ReferenceNodeIDs) == 0 && a.StoryboardNodeID == "" && a.StoryboardRowID == "" {
		return nil, a, nil
	}
	if err := validateCloudAgentModelIntentArgs(a); err != nil {
		return nil, a, err
	}
	canvas, _, doc, err := s.repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, a, err
	}
	intent, err := s.cloudAgentModelIntentFromDocumentWithArgs(userID, canvas.ProjectID, arguments, a, doc)
	if err != nil {
		return nil, a, err
	}
	return intent, a, nil
}

// validateCloudAgentModelIntentArgs 只校验与单据形状有关的冲突；能力与规格匹配由
// 每个候选的准入判断给出，不能在这里猜某条线路支持什么。
func validateCloudAgentModelIntentArgs(a cloudAgentModelIntentArgs) error {
	if !cloudAgentGenerationModeSupported(a.Mode) {
		return cloudAgentModelQueryRequired("mode", "请指定支持的生成模式（image、video 或 audio）")
	}
	if len(a.ReferenceNodeIDs) > 16 {
		return cloudAgentFieldError("referenceNodeIds", "item_count", "参考节点最多16个")
	}
	if a.StoryboardNodeID != "" && a.StoryboardRowID == "" {
		return cloudAgentFieldError("storyboardRowId", "required", "使用分镜时必须提供分镜行 ID")
	}
	if a.StoryboardNodeID == "" && a.StoryboardRowID != "" {
		return cloudAgentFieldError("storyboardNodeId", "required", "分镜行必须与分镜表节点同时传入")
	}
	if (a.StoryboardNodeID != "") && len(a.ReferenceNodeIDs) > 0 {
		return cloudAgentFieldError("referenceNodeIds", "mutually_exclusive", "分镜查询从行读取输入，不能另传参考节点")
	}
	if a.Mode != "video" {
		if a.DurationSeconds > 0 {
			return cloudAgentFieldError("durationSeconds", "invalid_value", "只有视频查询需要时长")
		}
		if a.VideoGenerateAudio != nil {
			return cloudAgentFieldError("videoGenerateAudio", "invalid_value", "只有视频查询需要同步音频开关")
		}
	}
	return nil
}

func (s *Service) cloudAgentModelIntentFromDocumentWithArgs(userID, projectID, arguments string, a cloudAgentModelIntentArgs, doc map[string]any) (*logicalmodel.Intent, error) {
	rowDuration := 0
	if a.StoryboardNodeID != "" {
		referenceNodeIDs, duration, err := cloudAgentResolveModelIntentStoryboard(doc, arguments, a.Mode, a.StoryboardNodeID, a.StoryboardRowID)
		if err != nil {
			return nil, err
		}
		if duration > 0 && a.DurationSeconds > 0 && a.DurationSeconds != duration {
			return nil, cloudAgentFieldError("durationSeconds", "mutually_exclusive", "显式时长与分镜行时长不一致；请省略 durationSeconds 以使用行时长，或先修改分镜行")
		}
		a.ReferenceNodeIDs = referenceNodeIDs
		rowDuration = duration
	}
	refs, err := cloudAgentCollectModelIntentReferences(s.repo, userID, projectID, doc, a.ReferenceNodeIDs)
	if err != nil {
		return nil, err
	}
	if err := validateCloudAgentMediaReferences(a.Mode, refs); err != nil {
		return nil, err
	}
	refs["mode"] = a.Mode
	if config := cloudAgentModelIntentConfig(a, rowDuration); config != nil {
		refs["config"] = config
	}
	operation := cloudAgentMediaOperation(a.Mode, refs)
	if a.Mode == "video" {
		operation = ""
	}
	intent := logicalmodel.IntentFromTaskInput(refs, "canvas_"+a.Mode, operation)
	// 路由意图只统计输入数；查询报价还需保留资源库已知时长。
	// 任一时长未知时沿用报价的 estimated 合同，真实提交仍以后端实测为准。
	if videos, ok := refs["referenceVideos"].([]any); ok {
		durations := make([]int64, 0, len(videos))
		for _, raw := range videos {
			video, _ := raw.(map[string]any)
			duration, err := strconv.ParseInt(stringValue(video["durationMs"]), 10, 64)
			if err != nil || duration <= 0 {
				durations = nil
				break
			}
			durations = append(durations, duration)
		}
		intent.ReferenceVideoDurationsMs = durations
	}
	return &intent, nil
}

// cloudAgentModelIntentConfig 把公开规格转成与生成入口同名的任务配置键：
// 视频时长沿用 videoSeconds，视频质量沿用 vquality，图片参数保持 JSON 合同。
func cloudAgentModelIntentConfig(a cloudAgentModelIntentArgs, rowDuration int) map[string]any {
	config := map[string]any{}
	if value := strings.TrimSpace(a.Size); value != "" {
		config["size"] = value
	}
	switch a.Mode {
	case "image":
		if value := strings.TrimSpace(a.Quality); value != "" {
			config["quality"] = value
		}
		if value := strings.TrimSpace(a.ImageResolution); value != "" {
			config["imageResolution"] = value
		}
		if value := strings.TrimSpace(a.ImageParameters); value != "" {
			config["imageParameters"] = value
		}
	case "video":
		if value := strings.TrimSpace(a.Quality); value != "" {
			config["vquality"] = value
		}
		seconds := a.DurationSeconds
		if rowDuration > 0 {
			seconds = rowDuration
		}
		if seconds > 0 {
			config["videoSeconds"] = strconv.Itoa(seconds)
		}
		if a.VideoGenerateAudio != nil {
			config["videoGenerateAudio"] = strconv.FormatBool(*a.VideoGenerateAudio)
		}
	}
	if len(config) == 0 {
		return nil
	}
	return config
}

// cloudAgentResolveModelIntentStoryboard 解析分镜行输入：校验参数冲突并解析出
// 参考节点与行时长。
func cloudAgentResolveModelIntentStoryboard(doc map[string]any, arguments, mode, storyboardNodeID, storyboardRowID string) ([]string, int, error) {
	args := cloudAgentMediaArgs{Mode: mode, StoryboardNodeID: storyboardNodeID, StoryboardRowID: storyboardRowID}
	if err := validateCloudAgentStoryboardInput(arguments, args); err != nil {
		return nil, 0, err
	}
	resolved, _, err := resolveCloudAgentStoryboardGeneration(doc, args)
	if err != nil {
		return nil, 0, err
	}
	return resolved.ReferenceNodeIDs, resolved.Duration, nil
}

// cloudAgentCollectModelIntentReferences 逐个解析参考节点为媒体引用；空 ID、
// 重复或不存在的节点直接拒绝。
func cloudAgentCollectModelIntentReferences(repo *repository.Repository, userID, projectID string, doc map[string]any, referenceNodeIDs []string) (map[string]any, error) {
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return nil, err
	}
	refs := map[string]any{}
	seen := map[string]bool{}
	for _, id := range referenceNodeIDs {
		if id == "" || seen[id] || nodes[id] == nil {
			return nil, kernel.BadAuthRequest("参考节点不存在或重复")
		}
		seen[id] = true
		ref, field, err := cloudAgentMediaReference(repo, userID, projectID, nodes[id])
		if err != nil {
			return nil, err
		}
		list, _ := refs[field].([]any)
		refs[field] = append(list, ref)
	}
	return refs, nil
}
