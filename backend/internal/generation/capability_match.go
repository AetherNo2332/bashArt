// 能力规格的匹配原语：选项约束比较、图片尺寸预设解析与能力值归一化。
// 路由、准入、报价共用同一套口径，避免各处各写一份“相等/包含”判断。

package generation

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// NormalizeCapability 归一化能力类型；未知类型返回空。
func NormalizeCapability(value string) string {
	switch normalized := strings.ToLower(strings.TrimSpace(value)); normalized {
	case "text", "image", "video", "audio":
		return normalized
	default:
		return ""
	}
}

// NormalizeModelRequestOption 归一化请求选项值；视频清晰度统一为带 p 的写法。
func NormalizeModelRequestOption(name string, value any) any {
	canonicalName := CanonicalCapabilityOptionName(name)
	if canonicalName == "quality" || canonicalName == "size" || canonicalName == "imageResolution" {
		if text, ok := value.(string); ok {
			return strings.ToLower(strings.TrimSpace(text))
		}
		return value
	}
	if canonicalName != "vquality" {
		return value
	}
	resolution, ok := value.(string)
	if !ok {
		return value
	}
	switch strings.ToLower(strings.TrimSpace(resolution)) {
	case "low", "480", "480p":
		return "480p"
	case "720", "720p":
		return "720p"
	case "1080", "1080p":
		return "1080p"
	case "2k", "1440", "1440p":
		return "1440p"
	case "4k", "2160", "2160p":
		return "2160p"
	default:
		// Providers expose additional resolutions such as 768P and 960P.
		pixels := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(resolution)), "p")
		if numeric, err := strconv.Atoi(pixels); err == nil && numeric > 0 {
			return strconv.Itoa(numeric) + "p"
		}
		return value
	}
}

// ContainsNormalized 判断归一化后的切片是否包含目标值。
func ContainsNormalized(values []string, expected string) bool {
	for _, value := range values {
		if NormalizeCapabilityValue(value) == expected {
			return true
		}
	}
	return false
}

// InactiveCapabilityOptionValue 判断取值是否表示“未请求该参数”。
// 空值和图片质量/分辨率的 auto/any 不构成请求；其他非空字符串、true、非零数字仍视为真实要求。
func InactiveCapabilityOptionValue(name string, value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case bool:
		return !typed
	case string:
		normalized := strings.TrimSpace(typed)
		if normalized == "" {
			return true
		}
		return (name == "quality" || name == "imageResolution") && (strings.EqualFold(normalized, "auto") || strings.EqualFold(normalized, "any"))
	case float64:
		return typed == 0
	case float32:
		return typed == 0
	case int:
		return typed == 0
	case int64:
		return typed == 0
	}
	return false
}

// MatchOptionConstraint 判断选项取值是否满足声明约束；* 表示接受任意值。
func MatchOptionConstraint(name string, constraint OptionConstraint, value any) bool {
	if len(constraint.Values) > 0 {
		for _, candidate := range constraint.Values {
			if NormalizedScalar(candidate) == "*" {
				return true
			}
			if CapabilityOptionValuesEqual(name, candidate, value) {
				return true
			}
		}
		return false
	}
	number, ok := NumericScalar(value)
	if !ok {
		return false
	}
	if constraint.Min != nil && number < *constraint.Min {
		return false
	}
	if constraint.Max != nil && number > *constraint.Max {
		return false
	}
	if constraint.Step != nil && constraint.Min != nil {
		steps := (number - *constraint.Min) / *constraint.Step
		return math.Abs(steps-math.Round(steps)) < 1e-9
	}
	return true
}

// CapabilityImageSizePresetMatches 让路由用显式 tier + preset 映射比较公开尺寸意图与线路编码；
// 不做宽高数值相似度推断。
func CapabilityImageSizePresetMatches(spec CapabilitySpec, value any, options map[string]any) bool {
	size := spec.ImageSize
	if size == nil || len(size.Presets) == 0 {
		return false
	}
	text, ok := value.(string)
	if !ok {
		return false
	}
	var tier any
	if spec.ImageParameters == nil {
		tier = options["quality"]
	}
	if _, independent := spec.Options["imageResolution"]; independent {
		resolution := CapabilityStringValue(options["imageResolution"])
		if resolution == "" || strings.EqualFold(resolution, "auto") || strings.EqualFold(resolution, "any") {
			return false
		}
		tier = resolution
	}
	_, matched := DeclaredImageSizePreset(size.Presets, text, CapabilityStringValue(tier), "")
	return matched
}

// CapabilityStringValue 把任意值格式化为去空白的文本；nil 返回空。
func CapabilityStringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

// CapabilityOptionValuesEqual 按能力选项口径比较两个取值；vquality 允许别名。
func CapabilityOptionValuesEqual(name string, candidate any, value any) bool {
	left := NormalizedScalar(candidate)
	right := NormalizedScalar(value)
	if CanonicalCapabilityOptionName(name) == "vquality" {
		// Compare using the same aliases as request intents and price tiers.
		left = strings.TrimSuffix(NormalizedScalar(NormalizeModelRequestOption(name, left)), "p")
		right = strings.TrimSuffix(NormalizedScalar(NormalizeModelRequestOption(name, right)), "p")
	}
	return left == right
}

// NormalizedScalar 把标量格式化为稳定文本，供比较与去重使用。
func NormalizedScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return NormalizeCapabilityValue(typed)
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		encoded, _ := json.Marshal(value)
		return string(encoded)
	}
}

// NumericScalar 把标量解析为数字。
func NumericScalar(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

// DeclaredImageSizePreset 在声明的预设表里按 tier + 比例/像素精确匹配，不做数值猜测。
func DeclaredImageSizePreset(presets []ImageSizePreset, value string, quality string, fallbackQuality string) (ImageSizePreset, bool) {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "auto") {
		return ImageSizePreset{}, false
	}
	tier := strings.TrimSpace(quality)
	if tier == "" {
		tier = strings.TrimSpace(fallbackQuality)
	}
	ratio := ""
	if strings.Contains(value, ":") {
		ratio = NormalizeDeclaredImageRatio(value)
	}
	for _, preset := range presets {
		if tier != "" && !strings.EqualFold(strings.TrimSpace(preset.Tier), tier) {
			continue
		}
		if (ratio != "" && NormalizeDeclaredImageRatio(preset.Ratio) == ratio) || strings.EqualFold(strings.TrimSpace(preset.Size), value) {
			return preset, true
		}
	}
	return ImageSizePreset{}, false
}

// NormalizeDeclaredImageRatio 把比例或像素尺寸统一成约分后的 W:H 文本。
func NormalizeDeclaredImageRatio(value string) string {
	ratio := NormalizeImageAspectRatio(value)
	left, right, found := strings.Cut(ratio, ":")
	if !found {
		return ratio
	}
	width, widthErr := strconv.Atoi(left)
	height, heightErr := strconv.Atoi(right)
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return ratio
	}
	divisor := imageDimensionGCD(width, height)
	return strconv.Itoa(width/divisor) + ":" + strconv.Itoa(height/divisor)
}

// NormalizeImageAspectRatio 把 "WxH" 或 "W:H" 归一化成约分后的 W:H 文本。
func NormalizeImageAspectRatio(value string) string {
	value = strings.TrimSpace(strings.ToLower(strings.ReplaceAll(value, "×", "x")))
	if strings.Contains(value, ":") {
		return value
	}
	parts := strings.Split(value, "x")
	if len(parts) != 2 {
		return ""
	}
	width, widthErr := strconv.Atoi(parts[0])
	height, heightErr := strconv.Atoi(parts[1])
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return ""
	}
	divisor := imageDimensionGCD(width, height)
	return strconv.Itoa(width/divisor) + ":" + strconv.Itoa(height/divisor)
}

func imageDimensionGCD(left int, right int) int {
	for right != 0 {
		left, right = right, left%right
	}
	if left < 1 {
		return 1
	}
	return left
}
