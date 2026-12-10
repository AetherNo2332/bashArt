package mediaflow

import (
	"strings"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
)

type CloudAgentMediaSettings struct {
	ImageResolution            string `json:"imageResolution,omitempty"`
	ImageParameters            string `json:"imageParameters,omitempty"`
	DurationSeconds            *int   `json:"durationSeconds,omitempty"`
	VideoGenerateAudio         *bool  `json:"videoGenerateAudio,omitempty"`
	VideoWatermark             *bool  `json:"videoWatermark,omitempty"`
	VideoArkPrivateAssetUpload *bool  `json:"videoArkPrivateAssetUpload,omitempty"`
	LogicalModelID             string `json:"logicalModelId,omitempty"`
	ChannelID                  string `json:"channelId,omitempty"`
	ChannelModelKey            string `json:"channelModelKey,omitempty"`
	Size                       string `json:"size"`
	Quality                    string `json:"quality"`
}

func applyCloudAgentMediaApprovalSettings(args *Args, settings CloudAgentMediaSettings) error {
	if args.Mode != "image" && args.Mode != "video" {
		return kernel.BadAuthRequest("仅图片或视频生成审批支持修改模型和规格")
	}
	if cloudAgentMediaSettingsSelectModel(settings) {
		args.LogicalModelID, args.ChannelID, args.ChannelModelKey = settings.LogicalModelID, settings.ChannelID, settings.ChannelModelKey
		args.SelectionID, args.ChannelModelID = "", ""
	}
	// These settings now come directly from the user, not the Agent's proposal.
	args.Size, args.ImageResolution, args.Quality = settings.Size, settings.ImageResolution, settings.Quality
	args.ImageParameters = settings.ImageParameters
	if args.Mode == "video" {
		if settings.DurationSeconds != nil {
			if *settings.DurationSeconds < 0 {
				return kernel.BadAuthRequest("视频时长不能为负数")
			}
			args.Duration = *settings.DurationSeconds
		}
		args.VideoGenerateAudio = settings.VideoGenerateAudio
		args.VideoWatermark = settings.VideoWatermark
		args.VideoArkPrivateAssetUpload = settings.VideoArkPrivateAssetUpload
	}
	if args.Mode == "image" && (settings.DurationSeconds != nil || settings.VideoGenerateAudio != nil || settings.VideoWatermark != nil || settings.VideoArkPrivateAssetUpload != nil) {
		return kernel.BadAuthRequest("视频参数仅适用于视频生成审批")
	}
	return nil
}

func cloudAgentMediaSettingsSelectModel(settings CloudAgentMediaSettings) bool {
	return strings.TrimSpace(settings.LogicalModelID) != "" || strings.TrimSpace(settings.ChannelID) != "" || strings.TrimSpace(settings.ChannelModelKey) != ""
}

func validateCloudAgentResolvedMediaOptions(requested, resolved map[string]any) error {
	for _, key := range []string{"size", "videoSeconds", "vquality", "quality", "count", "videoGenerateAudio"} {
		actual := stringValue(resolved[key])
		// 带分辨率档位的图片模型在 admission 时把 quality 归一为 imageResolution。
		if key == "quality" && actual == "" {
			actual = stringValue(resolved["imageResolution"])
		}
		if value := stringValue(requested[key]); value != "" && !strings.EqualFold(value, actual) {
			return cpapp.CreationConflict("模型解析后的生成规格与审批参数不同，请重新读取目录并审批")
		}
	}
	return nil
}
