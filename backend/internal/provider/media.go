package provider

import (
	"errors"
	"net/http"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

// IsPublicMediaURL 只承认 http/https 的公网媒体地址；data URL 与本地路径不算。
func IsPublicMediaURL(value string) bool {
	lower := strings.ToLower(value)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// NormalizeImageQuality 把通用分辨率档位映射为图片质量档。
func NormalizeImageQuality(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1k":
		return "low"
	case "2k":
		return "medium"
	case "4k":
		return "high"
	default:
		return value
	}
}

// IsSeedanceVideoConfig 判断配置是否走 Seedance 视频请求形态。
func IsSeedanceVideoConfig(config generation.Config) bool {
	modelName := strings.ToLower(config.Model)
	return strings.Contains(modelName, "seedance") || strings.Contains(modelName, "doubao-seedance") || IsArkPlanVideoConfig(config)
}

// IsGrokVideoConfig 判断配置是否走 Grok 视频请求形态。
func IsGrokVideoConfig(config generation.Config) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(config.Model)), "grok")
}

// IsArkPlanVideoConfig 判断配置是否为方舟 Agent Plan 视频；图片协议明确排除。
func IsArkPlanVideoConfig(config generation.Config) bool {
	if !strings.Contains(strings.ToLower(config.BaseURL), "/api/plan/v3") {
		return false
	}
	iface := strings.TrimSpace(config.InterfaceType)
	if iface == string(model.ChannelInterfaceVolcengineArkImage) || iface == "volcengine-ark-agent-plan-image" {
		return false
	}
	return true
}

// OpenAIImageInputURL 校验文本多模态参考图：只接受 data:image 或公网 URL。
func OpenAIImageInputURL(media generation.Media) (string, error) {
	value := strings.TrimSpace(media.DataURL)
	if strings.HasPrefix(value, "data:image/") {
		return value, nil
	}
	if strings.HasPrefix(value, "data:") {
		return "", errors.New("参考图片 MIME 类型无效，请重新读取或上传图片")
	}
	value = strings.TrimSpace(media.URL)
	if strings.HasPrefix(value, "data:image/") || IsPublicMediaURL(value) {
		return value, nil
	}
	if strings.HasPrefix(value, "data:") {
		return "", errors.New("参考图片 MIME 类型无效，请重新读取或上传图片")
	}
	return "", errors.New("OpenAI 文本多模态参考图片需要公网 URL 或 base64 data URL")
}

// OpenAIVideoInputURL 校验文本多模态参考视频：只接受 data:video 或公网 URL。
func OpenAIVideoInputURL(media generation.Media) (string, error) {
	value := strings.TrimSpace(media.DataURL)
	if strings.HasPrefix(value, "data:video/") {
		return value, nil
	}
	if strings.HasPrefix(value, "data:") {
		return "", errors.New("参考视频 MIME 类型无效，请重新读取或上传视频")
	}
	value = strings.TrimSpace(media.URL)
	if strings.HasPrefix(value, "data:video/") || IsPublicMediaURL(value) {
		return value, nil
	}
	if strings.HasPrefix(value, "data:") {
		return "", errors.New("参考视频 MIME 类型无效，请重新读取或上传视频")
	}
	return "", errors.New("文本多模态参考视频需要公网 URL 或 base64 data URL")
}

// NormalizedMediaMimeType 优先使用声明的 MIME，缺失时按内容探测。
func NormalizedMediaMimeType(declared string, data []byte) string {
	declared = strings.TrimSpace(strings.Split(declared, ";")[0])
	if declared != "" && declared != "application/octet-stream" {
		return declared
	}
	detected := strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0])
	if detected == "" {
		return "application/octet-stream"
	}
	return detected
}

// ResourceUsesObjectStorage 判断资源是否由对象存储提供方托管（local 不算）。
func ResourceUsesObjectStorage(providerID string) bool {
	value := strings.ToLower(strings.TrimSpace(providerID))
	return value != "" && value != "local"
}
