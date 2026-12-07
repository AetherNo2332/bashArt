// 模型能力的单一真相：默认配置在 capability_defaults.go，本文件承载
// 保存/归一化共用的校验、选项与时长/比例规则。

package generation

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// DecodeModelCapabilityConfig 解析持久化的能力 JSON；空值表示未声明。
func DecodeModelCapabilityConfig(raw string) (*ModelCapabilityConfig, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var value ModelCapabilityConfig
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, err
	}
	return &value, nil
}

// ValidateTextCapabilityConfig 校验文本模型能力声明。
func ValidateTextCapabilityConfig(value *TextCapabilityConfig) error {
	if value.ContextWindowTokens < 4096 || value.ContextWindowTokens > 10000000 {
		return kernel.BadAuthRequest("文本模型上下文窗口必须在 4096-10000000 Token 之间")
	}
	if value.MaxOutputTokens < 256 || value.MaxOutputTokens > 1000000 || value.MaxOutputTokens >= value.ContextWindowTokens {
		return kernel.BadAuthRequest("文本模型最大输出 Token 必须小于上下文窗口且在 256-1000000 之间")
	}
	if value.References.PromptMaxChars < 1 || value.References.PromptMaxChars > 1000000 {
		return kernel.BadAuthRequest("提示词最大字符数必须在 1-1000000 之间")
	}
	for name, number := range map[string]int{"最大图片引用数": value.References.MaxImages, "最大视频引用数": value.References.MaxVideos} {
		if number < 0 || number > 100 {
			return kernel.BadAuthRequest(name + "必须在 0-100 之间")
		}
	}
	if value.References.MaxImageBytes < 0 || value.References.MaxVideoBytes < 0 {
		return kernel.BadAuthRequest("引用素材大小限制不能小于 0")
	}
	return nil
}

// ValidateVideoProcessingConfig 校验视频处理类模型的帧率与源时长声明。
func ValidateVideoProcessingConfig(value *VideoProcessingConfig) error {
	if value == nil {
		return nil
	}
	switch value.FPSPolicy {
	case VideoProcessingFPSKeepSource:
		if len(value.FPSOptions) > 0 {
			return kernel.BadAuthRequest("保持原帧率时不能配置可选帧率")
		}
	case VideoProcessingFPSUserSelect:
		if len(value.FPSOptions) == 0 || len(value.FPSOptions) > 16 {
			return kernel.BadAuthRequest("用户选择帧率时需配置 1-16 个可选帧率")
		}
		seen := map[int]bool{}
		for _, fps := range value.FPSOptions {
			if fps < 15 || fps > 120 || seen[fps] {
				return kernel.BadAuthRequest("可选帧率必须在 15-120 之间且不能重复")
			}
			seen[fps] = true
		}
	default:
		return kernel.BadAuthRequest("视频处理帧率策略仅支持保持原帧率或用户选择")
	}
	if value.MaxSourceSeconds < 0 || value.MaxSourceSeconds > DefaultVideoProcessingMaxSourceSeconds {
		return kernel.BadAuthRequest(fmt.Sprintf("源视频时长上限必须在 1-%d 秒之间（任务轮询上限为 1 小时）", DefaultVideoProcessingMaxSourceSeconds))
	}
	return nil
}

// ValidateVideoDuration 校验 range / enum 两种时长声明。
func ValidateVideoDuration(value VideoDurationConfig) error {
	switch value.Selection {
	case "range":
		if value.Min < 1 || value.Max < value.Min || value.Max > 3600 || value.Step < 1 || value.Default < value.Min || value.Default > value.Max || (value.Default-value.Min)%value.Step != 0 {
			return kernel.BadAuthRequest("视频时长范围或默认值无效")
		}
	case "enum":
		if len(value.Values) == 0 || len(value.Values) > 100 {
			return kernel.BadAuthRequest("视频固定时长至少需要一个选项")
		}
		values := append([]int(nil), value.Values...)
		sort.Ints(values)
		for index, item := range values {
			if item < 1 || item > 3600 || (index > 0 && values[index-1] == item) {
				return kernel.BadAuthRequest("视频固定时长选项无效或重复")
			}
		}
		if !ContainsInt(values, value.Default) {
			return kernel.BadAuthRequest("视频默认时长必须属于固定时长选项")
		}
	default:
		return kernel.BadAuthRequest("视频时长选择方式仅支持范围或固定值")
	}
	return nil
}

// VideoProcessingMaxSourceSeconds 返回生效的源视频时长上限。
func VideoProcessingMaxSourceSeconds(value *VideoProcessingConfig) int {
	if value == nil || value.MaxSourceSeconds <= 0 {
		return DefaultVideoProcessingMaxSourceSeconds
	}
	return value.MaxSourceSeconds
}

// VideoFPSBand 把帧率映射到火山 MediaKit 的计费档位：≤30、≤60、≤120。
func VideoFPSBand(fps float64) string {
	switch {
	case fps <= 0:
		return ""
	case fps <= 30:
		return "le30"
	case fps <= 60:
		return "le60"
	default:
		return "le120"
	}
}

// VideoDurationSupported 表示未显式关闭时长参数时保持支持。
func VideoDurationSupported(value *VideoCapabilityConfig) bool {
	return value == nil || value.DurationSupported == nil || *value.DurationSupported
}

// VideoDurationAllowed 判断秒数是否符合声明的时长合同。
func VideoDurationAllowed(value VideoDurationConfig, seconds int) bool {
	if value.Selection == "enum" {
		return ContainsInt(value.Values, seconds)
	}
	return seconds >= value.Min && seconds <= value.Max && value.Step > 0 && (seconds-value.Min)%value.Step == 0
}

// VideoDurationSpan 把可选时长归成等差区间：范围声明直接取上下限与步长；多于 3 档的等差枚举也按区间描述，
// 避免在提示里列出几十个档位。归不成区间时 ok 为 false，list 是从小到大的档位文本。
func VideoDurationSpan(value VideoDurationConfig) (low, high, step int, list string, ok bool) {
	if value.Selection != "enum" {
		return value.Min, value.Max, value.Step, "", true
	}
	values := append([]int(nil), value.Values...)
	sort.Ints(values)
	labels := make([]string, 0, len(values))
	for _, item := range values {
		labels = append(labels, strconv.Itoa(item))
	}
	list = strings.Join(labels, "、")
	if len(values) <= 3 {
		return 0, 0, 0, list, false
	}
	step = values[1] - values[0]
	for index := 2; index < len(values); index++ {
		if values[index]-values[index-1] != step {
			return 0, 0, 0, list, false
		}
	}
	return values[0], values[len(values)-1], step, list, step > 0
}

// VideoDurationAllowedLabel 用与 VideoDurationAllowed 相同的口径描述可选时长。
func VideoDurationAllowedLabel(value VideoDurationConfig) string {
	low, high, step, list, ok := VideoDurationSpan(value)
	switch {
	case !ok:
		return "可选 " + list + " 秒"
	case value.Selection != "enum":
		return fmt.Sprintf("%d–%d 秒，步长 %d", low, high, step)
	case step == 1:
		return fmt.Sprintf("可选 %d–%d 秒", low, high)
	}
	return fmt.Sprintf("可选 %d–%d 秒，步长 %d", low, high, step)
}

// VideoDurationSupportLabel 是写进业务提示的简短版本。
func VideoDurationSupportLabel(value VideoDurationConfig) string {
	low, high, step, list, ok := VideoDurationSpan(value)
	switch {
	case !ok:
		return list + " 秒"
	case step > 1:
		return fmt.Sprintf("%d–%d 秒（步长 %d）", low, high, step)
	}
	return fmt.Sprintf("%d–%d 秒", low, high)
}

// VideoRatioAllowed 判断比例或 WxH 是否命中声明值（允许 1% 的像素取整误差）。
func VideoRatioAllowed(options []string, value string) bool {
	value = strings.TrimSpace(strings.ToLower(strings.ReplaceAll(value, "×", "x")))
	if ContainsCapabilityString(options, value) {
		return true
	}
	parts := strings.Split(value, "x")
	if len(parts) != 2 {
		return false
	}
	width, widthErr := strconv.ParseFloat(parts[0], 64)
	height, heightErr := strconv.ParseFloat(parts[1], 64)
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return false
	}
	actual := width / height
	for _, option := range options {
		candidate := RatioValue(option)
		if candidate > 0 && AbsFloat(candidate-actual)/candidate < 0.01 {
			return true
		}
	}
	return false
}

// RatioValue 把 "16:9" 解析成浮点比例。
func RatioValue(value string) float64 {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0
	}
	width, widthErr := strconv.ParseFloat(parts[0], 64)
	height, heightErr := strconv.ParseFloat(parts[1], 64)
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return 0
	}
	return width / height
}

// NormalizeResolution 统一分辨率别名并补 p 后缀。
func NormalizeResolution(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimSuffix(value, "p")
	if value == "2k" {
		return "1440p"
	}
	if value == "4k" {
		return "2160p"
	}
	return value + "p"
}

// ContainsCapabilityString 做大小写不敏感的能力值匹配。
func ContainsCapabilityString(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(target)) {
			return true
		}
	}
	return false
}

// ContainsInt 判断整数切片是否包含目标值。
func ContainsInt(values []int, target int) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// AbsFloat 返回浮点绝对值。
func AbsFloat(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}

// NormalizeCapabilityValue 归一化能力枚举值。
func NormalizeCapabilityValue(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// CanonicalCapabilityOptionName 把协议别名映射为内部能力字段名。
func CanonicalCapabilityOptionName(value string) string {
	name := strings.TrimSpace(value)
	switch name {
	case "duration":
		return "videoSeconds"
	case "aspectRatio":
		return "size"
	case "resolution":
		return "vquality"
	default:
		return name
	}
}

// CanonicalModelOptionName 保留图片字段原名，其余走通用别名映射。
func CanonicalModelOptionName(capability, value string) string {
	if capability == "image" {
		return strings.TrimSpace(value)
	}
	return CanonicalCapabilityOptionName(value)
}

// IsCapabilityOptionFor 判断字段是否属于指定能力维度的路由约束。
func IsCapabilityOptionFor(capability string, name string) bool {
	switch NormalizeCapabilityValue(capability) {
	case "image":
		return name == "size" || name == "quality" || name == "imageResolution" || name == "transparentBackground" || name == "count"
	case "video":
		return name == "size" || name == "videoSeconds" || name == "vquality" || name == "videoGenerateAudio" || name == "videoWatermark" || name == "fpsBand"
	case "audio":
		return name == "audioVoice" || name == "audioFormat" || name == "audioSpeed" || name == "audioInstructions"
	case "text":
		// systemPrompt 是请求内容，不是供应线路能力维度，不能参与路由匹配。
		return false
	default:
		return false
	}
}

// IsProviderCapabilityOption 判断字段是否属于任一供应线路能力维度。
func IsProviderCapabilityOption(name string) bool {
	return IsCapabilityOptionFor("image", name) || IsCapabilityOptionFor("video", name) || IsCapabilityOptionFor("audio", name) || IsCapabilityOptionFor("text", name)
}

// ApplyModelSpecificVideoCapability 应用按模型名的特例修正（当前为 Agnes 2.5 系列）。
func ApplyModelSpecificVideoCapability(profile *VideoCapabilityConfig, protocol string, modelName string) *VideoCapabilityConfig {
	if profile == nil || model.ChannelInterfaceType(strings.TrimSpace(protocol)) != model.ChannelInterfaceAgnesVideo {
		return profile
	}
	normalizedModel := strings.ToLower(strings.TrimSpace(modelName))
	if normalizedModel != "agnes-video-2.5" && normalizedModel != "agnes-video-2.5-flash" {
		return profile
	}
	value := *profile
	value.References = profile.References
	flash := normalizedModel == "agnes-video-2.5-flash"
	value.References.MaxImages = 9
	value.References.MaxVideos = 3
	value.References.MaxAudios = 3
	value.References.MaxVideoBytes = 200 * 1024 * 1024
	value.References.MaxVideoDuration = 15
	value.References.MaxAudioBytes = 15 * 1024 * 1024
	value.References.MaxAudioDuration = 15
	if flash {
		value.References.MaxImages = 5
		value.References.MaxVideos = 0
		value.References.MaxVideoBytes = 0
		value.References.MaxVideoDuration = 0
	}
	value.Duration = VideoDurationConfig{Selection: "range", Min: 4, Max: 12, Step: 1, Default: 5}
	value.Ratios = []string{"21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}
	value.DefaultRatio = "16:9"
	value.Resolutions = []string{"720P", "960P", "2K"}
	if flash {
		value.Resolutions = []string{"720P"}
	}
	value.DefaultResolution = "720P"
	value.GenerateAudio = VideoBooleanConfig{Supported: false, Default: false}
	value.Watermark = VideoBooleanConfig{Supported: false, Default: false}
	value.Operations = []string{"text_to_video", "image_to_video", "reference_to_video", "audio_to_video"}
	value.DefaultOperation = "text_to_video"
	return &value
}

// OpenAIImageDefaultPixelSize 从默认换算表取「比例 + 档位」对应的像素尺寸。
func OpenAIImageDefaultPixelSize(ratio string, tier string) (ImageSizePreset, bool) {
	index := -1
	switch tier {
	case "1k":
		index = 0
	case "2k":
		index = 1
	case "4k":
		index = 2
	}
	if index < 0 {
		return ImageSizePreset{}, false
	}
	for _, entry := range openAIImageDefaultSizeTable {
		if entry.ratio != ratio {
			continue
		}
		size := entry.tierSizes[index]
		widthText, heightText, found := strings.Cut(size, "x")
		width, widthErr := strconv.Atoi(widthText)
		height, heightErr := strconv.Atoi(heightText)
		if !found || widthErr != nil || heightErr != nil {
			return ImageSizePreset{}, false
		}
		return ImageSizePreset{Tier: tier, Ratio: ratio, Size: size, Width: width, Height: height}, true
	}
	return ImageSizePreset{}, false
}

// NormalizeLegacyImageResolutionConfig 把已证实以 quality 表示档位的旧配置投影为 resolution。
// 投影只发生在内存中；持久化能力与历史任务输入保持不变。
func NormalizeLegacyImageResolutionConfig(protocol string, image *ImageCapabilityConfig) {
	if image == nil || image.Resolution.Supported || !image.Quality.Supported {
		return
	}
	allowed := legacyImageResolutionTiers(protocol)
	if len(allowed) == 0 {
		return
	}
	values := make([]string, 0, len(image.Quality.Values))
	for _, value := range image.Quality.Values {
		value = strings.ToLower(strings.TrimSpace(value))
		if !allowed[value] {
			return
		}
		values = append(values, value)
	}
	defaultValue := strings.ToLower(strings.TrimSpace(image.Quality.Default))
	if len(values) == 0 || !allowed[defaultValue] || !ContainsCapabilityString(values, defaultValue) {
		return
	}
	image.Resolution = ImageResolutionConfig{Supported: true, Values: values, Default: defaultValue}
	image.Quality = ImageQualityConfig{Supported: false, Values: []string{}, Default: "auto"}
}

// LegacyImageResolutionProtocol 表示该协议存在需要投影的旧 quality 档位语义。
func LegacyImageResolutionProtocol(protocol string) bool {
	return len(legacyImageResolutionTiers(protocol)) > 0
}

func legacyImageResolutionTiers(protocol string) map[string]bool {
	switch strings.TrimSpace(protocol) {
	case string(model.ChannelInterfaceGrokImage):
		return map[string]bool{"1k": true, "2k": true}
	case "agnes-image":
		return map[string]bool{"1k": true, "2k": true, "4k": true}
	case "km-kemei-seedream":
		return map[string]bool{"1k": true, "1.5k": true, "2k": true}
	default:
		return nil
	}
}
