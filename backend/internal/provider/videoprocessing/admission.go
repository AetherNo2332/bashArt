package videoprocessing

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Service) prepareVideoProcessingTask(userID string, input map[string]any) (*videoProcessingAdmission, error) {
	metadata, _ := input["metadata"].(map[string]any)
	if metadata != nil {
		delete(metadata, MetadataKey)
	}
	config, _ := input["config"].(map[string]any)
	if stringValue(input["mode"]) != "video" || config == nil {
		return nil, nil
	}
	channelID := strings.TrimSpace(stringValue(config["channelId"]))
	modelKey := strings.TrimPrefix(strings.TrimSpace(stringValue(config["model"])), "models/")
	if channelID == "" || modelKey == "" {
		return nil, nil
	}
	selected, err := s.models.ProcessingModel(channelID, modelKey)
	if errors.Is(err, errDeferredLookup) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !selected.Processing {
		return nil, nil
	}
	if selected.Video == nil || selected.Video.Processing == nil {
		return nil, kernel.BadAuthRequest("视频处理模型尚未配置处理参数，请联系管理员")
	}
	resource, source, err := s.processingSource(userID, input, selected.Video.Processing)
	if err != nil {
		return nil, err
	}
	return applyProcessingInput(input, metadata, config, selected, resource, source)
}

func (s *Service) processingSource(userID string, input map[string]any, processing *generation.VideoProcessingConfig) (*model.Resource, map[string]any, error) {
	videos, _ := input["referenceVideos"].([]any)
	if len(videos) != 1 {
		return nil, nil, kernel.BadAuthRequest("视频处理需要且只能提交一个源视频")
	}
	if images, _ := input["referenceImages"].([]any); len(images) > 0 {
		return nil, nil, kernel.BadAuthRequest("视频处理不接受参考图片")
	}
	if audios, _ := input["referenceAudios"].([]any); len(audios) > 0 {
		return nil, nil, kernel.BadAuthRequest("视频处理不接受参考音频")
	}
	source, _ := videos[0].(map[string]any)
	if source == nil {
		return nil, nil, kernel.BadAuthRequest("源视频引用格式无效")
	}
	storageKey := strings.TrimSpace(stringValue(source["storageKey"]))
	if !strings.HasPrefix(storageKey, "resource:") {
		return nil, nil, kernel.BadAuthRequest("源视频需先保存到资源库后再处理")
	}
	resource, err := s.repo.ResourceForUser(userID, strings.TrimPrefix(storageKey, "resource:"))
	if err != nil || resource == nil {
		return nil, nil, kernel.BadAuthRequest("源视频资源不存在或无权访问")
	}
	if resource.Status != model.ResourceStatusReady {
		return nil, nil, kernel.BadAuthRequest("源视频尚未上传完成")
	}
	if mime := strings.ToLower(strings.TrimSpace(resource.MimeType)); mime != "" && !strings.HasPrefix(mime, "video/") {
		return nil, nil, kernel.BadAuthRequest("源资源不是视频")
	}
	durationMs := resource.DurationMs
	if durationMs <= 0 {
		return nil, nil, kernel.BadAuthRequest("无法读取源视频时长，请重新上传后再试")
	}
	maxSeconds := generation.VideoProcessingMaxSourceSeconds(processing)
	if durationMs > int64(maxSeconds)*1000 {
		return nil, nil, kernel.BadAuthRequest(fmt.Sprintf("源视频时长超过 %d 秒上限，请先截取片段后再处理", maxSeconds))
	}
	if err := validateVideoProcessingSourceSize(resource.Width, resource.Height); err != nil {
		return nil, nil, err
	}
	return resource, source, nil
}

func applyProcessingInput(input, metadata, config map[string]any, selected ProcessingModel, resource *model.Resource, source map[string]any) (*videoProcessingAdmission, error) {
	protocolID := selected.ProtocolID
	profile := selected.Video
	processing := profile.Processing
	durationMs := resource.DurationMs
	seconds := int((durationMs + 999) / 1000)

	if metadata == nil {
		metadata = map[string]any{}
		input["metadata"] = metadata
	}
	allOptions, _ := metadata["providerOptions"].(map[string]any)
	if allOptions == nil {
		allOptions = map[string]any{}
	}
	options, _ := allOptions[protocolID].(map[string]any)
	if options == nil {
		options = map[string]any{}
	}
	band, err := normalizeVideoProcessingOptions(processing, options)
	if err != nil {
		return nil, err
	}
	// 只保留本 provider 命名空间，避免其它插件字段漂入上游请求。
	metadata["providerOptions"] = map[string]any{protocolID: options}
	metadata[MetadataKey] = true
	metadata["videoEditOperation"] = profile.DefaultOperation

	config["videoSeconds"] = strconv.Itoa(seconds)
	config["fpsBand"] = band
	for _, key := range []string{"size", "videoGenerateAudio", "videoWatermark"} {
		delete(config, key)
	}
	if capabilityOptions, ok := input["capabilityOptions"].(map[string]any); ok {
		for _, key := range []string{"size", "videoGenerateAudio", "videoWatermark"} {
			delete(capabilityOptions, key)
		}
		capabilityOptions["videoSeconds"] = seconds
		capabilityOptions["fpsBand"] = band
	}
	source["durationMs"] = durationMs
	source["width"], source["height"] = resource.Width, resource.Height

	prompt := strings.TrimSpace(selected.Name)
	if prompt == "" {
		prompt = "视频处理"
	}
	if resolution := strings.TrimSpace(stringValue(config["vquality"])); resolution != "" {
		prompt += "（" + resolution + "）"
	}
	return &videoProcessingAdmission{Prompt: prompt}, nil
}

func validateVideoProcessingSourceSize(width, height int) error {
	if width <= 0 || height <= 0 {
		return nil
	}
	short, long := min(width, height), max(width, height)
	if short < 360 || short > 1080 || long > 1920 {
		return kernel.BadAuthRequest(fmt.Sprintf("源视频分辨率 %dx%d 不受支持：短边需在 360-1080、长边不超过 1920", width, height))
	}
	return nil
}

func normalizeVideoProcessingOptions(processing *generation.VideoProcessingConfig, options map[string]any) (string, error) {
	band := "le30"
	switch processing.FPSPolicy {
	case generation.VideoProcessingFPSKeepSource:
		// 保持原帧率：不向上游发送 fps，按 ≤30fps 档预扣。
		delete(options, "fps")
	case generation.VideoProcessingFPSUserSelect:
		fps, ok := generation.NumericScalar(options["fps"])
		if !ok || fps != math.Trunc(fps) || !generation.ContainsInt(processing.FPSOptions, int(fps)) {
			return "", kernel.BadAuthRequest("请选择后台允许的输出帧率")
		}
		options["fps"] = int(fps)
		band = generation.VideoFPSBand(fps)
	default:
		return "", kernel.BadAuthRequest("视频处理帧率策略无效，请联系管理员")
	}
	if raw, exists := options["bitrate_level"]; exists && raw != nil && strings.TrimSpace(fmt.Sprint(raw)) != "" {
		level := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
		if level != "low" && level != "medium" && level != "high" {
			return "", kernel.BadAuthRequest("码率档位仅支持 low、medium、high")
		}
		options["bitrate_level"] = level
	} else {
		delete(options, "bitrate_level")
	}
	if err := normalizeBitrate(options); err != nil {
		return "", err
	}
	for key := range options {
		switch key {
		case "fps", "bitrate_level", "bitrate":
		default:
			delete(options, key)
		}
	}
	return band, nil
}

func normalizeBitrate(options map[string]any) error {
	if raw, exists := options["bitrate"]; exists && raw != nil && strings.TrimSpace(fmt.Sprint(raw)) != "" {
		bitrate, ok := generation.NumericScalar(raw)
		if !ok || bitrate != math.Trunc(bitrate) || bitrate < 10 || bitrate > 150000 {
			return kernel.BadAuthRequest("精确码率需为 10-150000 之间的整数（kbps）")
		}
		options["bitrate"] = int(bitrate)
	} else {
		delete(options, "bitrate")
	}
	return nil
}
