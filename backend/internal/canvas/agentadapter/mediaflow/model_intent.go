package mediaflow

import (
	"strconv"
	"strings"
)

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

type IntentArgs = cloudAgentModelIntentArgs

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
