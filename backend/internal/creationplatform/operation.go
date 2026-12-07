package creationplatform

import (
	"strings"

	"yingce/backend/internal/generation/imageop"
)

// TaskType 返回能力对应的标准后端任务类型；无效能力返回空串。
func TaskType(capability Capability) string {
	normalized := Capability(strings.ToLower(strings.TrimSpace(string(capability))))
	if !normalized.Valid() {
		return ""
	}
	return "canvas_" + string(normalized)
}

// ReferenceGroupKey 返回参考素材类型在任务输入中对应的分组键。
func ReferenceGroupKey(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "image":
		return "referenceImages"
	case "video":
		return "referenceVideos"
	case "audio":
		return "referenceAudios"
	default:
		return ""
	}
}

// DeriveImageOperation 按图片参考数量推导生图操作名。
func DeriveImageOperation(imageCount int) string {
	return imageop.DeriveImageOperation(imageCount)
}

// DeriveVideoOperation 按参考素材类型与角色推导视频操作名：
// 有参考视频或非首尾帧参考图时为 reference_to_video；仅首尾帧为 image_to_video；
// 仅有音频参考为 audio_to_video；无参考时为 text_to_video。
func DeriveVideoOperation(references []ReferenceResource) string {
	hasFrame, hasAudio := false, false
	for _, ref := range references {
		kind := strings.ToLower(strings.TrimSpace(ref.Kind))
		role := strings.ToLower(strings.TrimSpace(ref.Role))
		switch kind {
		case "video":
			return "reference_to_video"
		case "image":
			if role != "first_frame" && role != "last_frame" {
				return "reference_to_video"
			}
			hasFrame = true
		case "audio":
			hasAudio = true
		}
	}
	if hasFrame {
		return "image_to_video"
	}
	if hasAudio {
		return "audio_to_video"
	}
	return "text_to_video"
}

// DeriveOperation 为各业务消费者提供统一的操作名推导：显式传入非空操作名时优先保留，
// 否则按能力与参考素材推导标准操作名。
func DeriveOperation(capability Capability, explicit string, references []ReferenceResource) string {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed
	}
	switch Capability(strings.ToLower(strings.TrimSpace(string(capability)))) {
	case CapabilityText:
		return "text"
	case CapabilityImage:
		imageCount := 0
		for _, ref := range references {
			if strings.EqualFold(strings.TrimSpace(ref.Kind), "image") {
				imageCount++
			}
		}
		return DeriveImageOperation(imageCount)
	case CapabilityVideo:
		return DeriveVideoOperation(references)
	case CapabilityAudio:
		return "text_to_audio"
	default:
		return ""
	}
}
