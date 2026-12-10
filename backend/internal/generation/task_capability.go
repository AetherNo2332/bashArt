package generation

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// TaskModelFacts contains no transport credential or repository handle.

type TaskModelFacts struct{ CapabilityConfigJSON, Protocol, ProviderModelKey, ModelKey string }

// TaskValidator adapts capability facts and protocol rules at the input boundary.

// Normalize exchanges Raw JSON because capability schemas contain option maps.

type TaskValidator struct {
	Lookup func(string, string) (*TaskModelFacts, error)

	Normalize func(string, string, string, json.RawMessage) (json.RawMessage, error)

	ValidateThinking func(string) error

	ValidateWorkflow func(string, json.RawMessage) error
}

func (s *TaskValidator) lookup(channel, key string) (*TaskModelFacts, error) {

	if s == nil || s.Lookup == nil {
		return nil, kernel.BadAuthRequest("当前系统渠道模型未配置或已停用")
	}
	return s.Lookup(channel, key)

}

func (s *TaskValidator) normalize(capability, protocolID, modelName string, value *ModelCapabilityConfig) (*ModelCapabilityConfig, error) {

	if s == nil || s.Normalize == nil {
		return nil, errors.New("model capability normalizer is unavailable")
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	raw, err = s.Normalize(capability, protocolID, modelName, raw)
	if err != nil {
		return nil, err
	}

	var result *ModelCapabilityConfig
	err = json.Unmarshal(raw, &result)
	return result, err

}

func (s *TaskValidator) normalized(item *TaskModelFacts) (*ModelCapabilityConfig, error) {

	profile, err := DecodeModelCapabilityConfig(item.CapabilityConfigJSON)
	if err != nil {
		return nil, err
	}

	return s.normalize("image", item.Protocol, kernel.FirstNonEmpty(item.ProviderModelKey, item.ModelKey), profile)

}

func (s *TaskValidator) validateThinking(level string) error {
	if s == nil || s.ValidateThinking == nil {
		return errors.New("thinking validator is unavailable")
	}
	return s.ValidateThinking(level)
}

func (s *TaskValidator) validateWorkflow(mode string, config Config) error {
	if s == nil || s.ValidateWorkflow == nil {
		return errors.New("workflow validator is unavailable")
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return err
	}
	return s.ValidateWorkflow(mode, raw)
}

// ValidateTaskCapability returns input even on failure: size/parameter normalization

// may have already changed the canonical input before a later validation rejects it.

func (s *TaskValidator) ValidateTaskCapability(raw json.RawMessage) (json.RawMessage, error) {

	var input map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&input); err != nil {
		return raw, kernel.BadAuthRequest("任务输入格式无效")
	}

	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return raw, kernel.BadAuthRequest("任务输入格式无效")
	}

	err := s.validateTaskCapability(input)
	next, encodeErr := json.Marshal(input)
	if encodeErr != nil {
		return raw, encodeErr
	}
	return next, err

}

func taskPrompt(config Config, prompt string) string {
	if system := strings.TrimSpace(config.SystemPrompt); system != "" {
		return system + "\n\n" + prompt
	}
	return prompt
}

func isWorkflowProviderInterface(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return value == string(model.ChannelInterfaceRunningHubImage) || value == string(model.ChannelInterfaceRunningHubVideo) || value == string(model.ChannelInterfaceRunningHubAudio)
}

func SystemChannelIDFromBaseURL(baseURL string) string {

	value := strings.TrimSpace(baseURL)

	lowerValue := strings.ToLower(value)

	for _, marker := range []string{"/api/ai/system/", "/api/"} {

		index := strings.LastIndex(lowerValue, marker)

		if index < 0 {

			continue

		}

		id := strings.Trim(value[index+len(marker):], "/")

		if queryIndex := strings.IndexAny(id, "?#"); queryIndex >= 0 {

			id = id[:queryIndex]

		}

		if slash := strings.Index(id, "/"); slash >= 0 {

			continue

		}

		id = strings.TrimSpace(id)

		if id == "" {

			continue

		}

		switch strings.ToLower(id) {

		case "v1", "v1beta", "v2", "v3", "plan", "ai":

			continue

		default:

			return id

		}

	}

	return ""

}

func (s *TaskValidator) validateTaskCapability(input map[string]any) error {

	encoded, err := json.Marshal(input)

	if err != nil {

		return kernel.BadAuthRequest("任务输入格式无效")

	}

	var taskInput Input

	if err := json.Unmarshal(encoded, &taskInput); err != nil {

		return nil

	}

	if taskInput.Mode == "text" {

		if err := s.validateThinking(taskInput.TextOptions.ThinkingLevel); err != nil {

			return NewCapabilityArgumentError("thinkingLevel", "unsupported_value", err)

		}

		return s.ValidateTextTaskReferences(taskInput)

	}

	if taskInput.Mode != "image" && taskInput.Mode != "video" && taskInput.Mode != "audio" {

		return nil

	}

	if isWorkflowProviderInterface(taskInput.Config.InterfaceType) {

		if err := ValidateWorkflowProviderPromptLength(taskInput); err != nil {

			return err

		}

		return s.validateWorkflow(taskInput.Mode, taskInput.Config)

	}

	// 普通音频模型沿用主线的能力校验路径；当前专用能力表只覆盖图片和视频。

	if taskInput.Mode == "audio" {

		return nil

	}

	channelID := strings.TrimSpace(taskInput.Config.ChannelID)

	if channelID == "" {

		channelID = SystemChannelIDFromBaseURL(taskInput.Config.BaseURL)

	}

	if channelID == "" {

		return s.validateCustomChannelTaskCapability(input, taskInput)

	}

	item, err := s.lookup(channelID, ChannelModelKey(taskInput.Config))

	if err != nil {

		return kernel.BadAuthRequest("当前系统渠道模型未配置或已停用")

	}

	if taskInput.Mode == "image" {
		return s.validateManagedImage(input, taskInput, item)
	}

	return s.validateManagedVideo(input, taskInput, item)

}

func (s *TaskValidator) validateManagedImage(input map[string]any, taskInput Input, item *TaskModelFacts) error {

	profile, err := s.normalized(item)

	if err != nil {

		return kernel.BadAuthRequest("当前图片模型能力参数无效")

	}

	imageProfile := DefaultImageCapabilityConfig(string(item.Protocol), kernel.FirstNonEmpty(item.ProviderModelKey, item.ModelKey))

	if profile != nil && profile.Image != nil {

		imageProfile = profile.Image

	}

	imageProfile = ApplyModelSpecificImageCapability(imageProfile, string(item.Protocol), kernel.FirstNonEmpty(item.ProviderModelKey, item.ModelKey), taskInput.Config.APIFormat)

	// 旧线路没有换算表时按声明的档位补齐；补不齐就失败关闭，不能静默按 1K 出图。

	if imageProfile.Parameters == nil {

		FillMissingImageSizePresets(imageProfile, string(item.Protocol))

	}

	if presetErr := ImageSizePresetReadyError(imageProfile, string(item.Protocol)); presetErr != nil {

		return presetErr

	}

	return validateImageTaskWithResolvedSize(input, &taskInput, imageProfile)

}

func (s *TaskValidator) validateManagedVideo(input map[string]any, taskInput Input, item *TaskModelFacts) error {
	profile, err := DecodeModelCapabilityConfig(item.CapabilityConfigJSON)

	if err != nil || profile == nil || profile.Video == nil {

		return kernel.BadAuthRequest("当前视频模型尚未配置能力参数")

	}

	normalized, normalizeErr := s.normalize("video", string(item.Protocol), kernel.FirstNonEmpty(item.ProviderModelKey, item.ModelKey), profile)

	if normalizeErr != nil || normalized == nil || normalized.Video == nil {

		return kernel.BadAuthRequest("当前视频模型能力参数无效")

	}

	ApplyAutoDLVideoScreenSpec(&taskInput, normalized.Video)

	ApplyFixedVideoResolution(&taskInput, normalized.Video)

	if config, ok := input["config"].(map[string]any); ok {

		config["size"] = taskInput.Config.Size

		config["vquality"] = taskInput.Config.VQuality

	}

	return ValidateVideoTask(normalized.Video, taskInput)

}

func (s *TaskValidator) ValidateTextTaskReferences(input Input) error {

	if (len(input.ReferenceImages) == 0 && len(input.ReferenceVideos) == 0) || isWorkflowProviderInterface(input.Config.InterfaceType) {

		return nil

	}

	channelID := strings.TrimSpace(input.Config.ChannelID)

	if channelID == "" {

		channelID = SystemChannelIDFromBaseURL(input.Config.BaseURL)

	}

	if channelID == "" {

		if profile := input.Config.CapabilityConfig; profile != nil && profile.Text != nil {

			return ValidateTextReferenceLimits(profile.Text.References, input)

		}

		return nil

	}

	if s == nil || s.Lookup == nil {

		return kernel.BadAuthRequest("当前系统渠道模型未配置或已停用")

	}

	item, err := s.lookup(channelID, ChannelModelKey(input.Config))

	if err != nil || item == nil {

		return kernel.BadAuthRequest("当前系统渠道模型未配置或已停用")

	}

	profile, err := DecodeModelCapabilityConfig(item.CapabilityConfigJSON)

	if err != nil {

		return kernel.BadAuthRequest("当前文字模型能力参数无效")

	}

	if profile == nil || profile.Text == nil {

		return ValidateTextReferenceLimits(TextReferenceConfig{}, input)

	}

	return ValidateTextReferenceLimits(profile.Text.References, input)

}

func ValidateTextReferenceLimits(references TextReferenceConfig, input Input) error {

	if len(input.ReferenceImages) > 0 && references.MaxImages <= 0 {

		return NewCapabilityArgumentError("referenceNodeIds", "unsupported_value", kernel.BadAuthRequest("当前文字模型不支持图片输入，请选择支持看图的文字模型"))

	}

	if len(input.ReferenceVideos) == 0 {

		return nil

	}

	if references.MaxVideos <= 0 {

		return NewCapabilityArgumentError("referenceNodeIds", "unsupported_value", kernel.BadAuthRequest("当前文字模型未开启视频识别，请选择支持视频识别的文字模型"))

	}

	if len(input.ReferenceVideos) > references.MaxVideos {

		return NewCapabilityArgumentError("referenceNodeIds", "item_count", kernel.BadAuthRequest(fmt.Sprintf("当前文字模型最多识别 %d 个参考视频", references.MaxVideos)))

	}

	for _, media := range input.ReferenceVideos {

		if references.MaxVideoBytes > 0 && media.Bytes > references.MaxVideoBytes {

			return NewCapabilityArgumentError("referenceNodeIds", "unsupported_value", kernel.BadAuthRequest("参考视频文件超过当前文字模型大小限制"))

		}

	}

	return nil

}

func ValidateWorkflowProviderPromptLength(input Input) error {

	profile := input.Config.CapabilityConfig

	if input.Mode != "video" || profile == nil || profile.Video == nil {

		return nil

	}

	return ValidateModelPromptLength("视频", input.Prompt, profile.Video.References.PromptMaxChars)

}

func ValidateModelPromptLength(label string, prompt string, maxChars int) error {

	if maxChars <= 0 {

		return nil

	}

	actualChars := utf8.RuneCountInString(prompt)

	if actualChars <= maxChars {

		return nil

	}

	return kernel.BadAuthRequest(fmt.Sprintf("当前%s模型提示词最多 %d 个字符，完整提示词为 %d 个字符。系统不会自动截断，请精简当前输入、连线内容或技能上下文后重试", label, maxChars, actualChars))

}

func (s *TaskValidator) validateCustomChannelTaskCapability(input map[string]any, taskInput Input) error {

	if taskInput.Mode == "image" {

		profile := DefaultImageCapabilityConfig(taskInput.Config.InterfaceType, taskInput.Config.Model)

		if taskInput.Config.CapabilityConfig != nil && taskInput.Config.CapabilityConfig.Image != nil {

			profile = taskInput.Config.CapabilityConfig.Image

		}

		normalized, err := s.normalize("image", taskInput.Config.InterfaceType, taskInput.Config.Model, &ModelCapabilityConfig{Version: 1, Image: profile})

		if err != nil {

			return err

		}

		profile = normalized.Image

		if profile.Parameters == nil {

			FillMissingImageSizePresets(profile, taskInput.Config.InterfaceType)

		}

		if err := ImageSizePresetReadyError(profile, taskInput.Config.InterfaceType); err != nil {

			return err

		}

		return validateImageTaskWithResolvedSize(input, &taskInput, profile)

	}

	profile := taskInput.Config.CapabilityConfig

	if profile == nil || profile.Video == nil {

		if taskInput.Config.InterfaceType != string(model.ChannelInterfaceAgnesVideo) {

			return nil

		}

		profile = DefaultModelCapabilityConfigForModel(taskInput.Config.InterfaceType, taskInput.Config.Model)

	}

	normalized, err := s.normalize("video", taskInput.Config.InterfaceType, taskInput.Config.Model, profile)

	if err != nil || normalized == nil || normalized.Video == nil {

		return kernel.BadAuthRequest("当前视频模型能力参数无效")

	}

	ApplyAutoDLVideoScreenSpec(&taskInput, normalized.Video)

	if config, ok := input["config"].(map[string]any); ok {

		config["size"], config["vquality"] = taskInput.Config.Size, taskInput.Config.VQuality

	}

	return ValidateVideoTask(normalized.Video, taskInput)

}
