package canvasruntime

import (
	"strings"
	"yingce/backend/internal/generation"
)

func GreatestCommonDivisor(left, right int) int {
	for right != 0 {
		left, right = right, left%right
	}
	if left < 0 {
		return -left
	}
	return left
}

func OptionStringValues(constraint generation.OptionConstraint) []string {
	result := make([]string, 0, len(constraint.Values))
	for _, value := range constraint.Values {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			result = append(result, text)
		}
	}
	return result
}

func OptionIntValues(constraint generation.OptionConstraint) []int {
	result := make([]int, 0, len(constraint.Values))
	for _, value := range constraint.Values {
		if number, ok := CanvasVideoNumber(value); ok {
			result = append(result, int(number))
		}
	}
	return result
}

func CanvasVideoStringValues(raw any) []string {
	switch values := raw.(type) {
	case []string:
		return append([]string(nil), values...)
	case []any:
		result := make([]string, 0, len(values))
		for _, value := range values {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				result = append(result, text)
			}
		}
		return result
	}
	return nil
}

func CanvasVideoIntValues(raw any) []int {
	switch values := raw.(type) {
	case []int:
		return append([]int(nil), values...)
	case []any:
		result := make([]int, 0, len(values))
		for _, value := range values {
			if number, ok := CanvasVideoNumber(value); ok {
				result = append(result, int(number))
			}
		}
		return result
	}
	return nil
}

func CanvasVideoBoolValues(raw any) []bool {
	switch values := raw.(type) {
	case []bool:
		return append([]bool(nil), values...)
	case []any:
		result := make([]bool, 0, len(values))
		for _, value := range values {
			if flag, ok := value.(bool); ok {
				result = append(result, flag)
			}
		}
		return result
	}
	return nil
}

func CanvasVideoNumber(raw any) (float64, bool) {
	switch value := raw.(type) {
	case float64:
		return value, true
	case float32:
		return float64(value), true
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	case *float64:
		if value == nil {
			return 0, false
		}
		return *value, true
	case *int:
		if value == nil {
			return 0, false
		}
		return float64(*value), true
	case jsonNumber:
		number, err := value.Float64()
		return number, err == nil
	default:
		return 0, false
	}
}

type jsonNumber interface {
	Float64() (float64, error)
}

func mapStringValue(values map[string]any, key string) string {
	if values == nil {
		return ""
	}
	text, _ := values[key].(string)
	return strings.TrimSpace(text)
}

func mapValue(values map[string]any, key string) any {
	if values == nil {
		return nil
	}
	return values[key]
}

func CanvasVideoIntValue(value any, fallback int) int {
	if number, ok := CanvasVideoNumber(value); ok {
		return int(number)
	}
	return fallback
}

func VideoProfileDefaultRatio(profile *generation.VideoCapabilityConfig) string {
	if profile == nil {
		return ""
	}
	return profile.DefaultRatio
}

func VideoProfileDefaultResolution(profile *generation.VideoCapabilityConfig) string {
	if profile == nil {
		return ""
	}
	return profile.DefaultResolution
}

func CanvasVideoContainsInt(values []int, want int) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func AcceptedSemanticRatio(ratios []string, width, height float64) (string, bool) {
	for _, ratio := range ratios {
		candidateWidth, candidateHeight, ok := parseAspectRatio(ratio)
		if ok && ratioEquivalent(width, height, candidateWidth, candidateHeight) {
			return ratio, true
		}
	}
	return "", false
}

func canvasVideoApplyBooleanCapabilities(result *VideoNodeCapability, spec generation.CapabilitySpec, defaults map[string]any, profile *generation.VideoCapabilityConfig) {
	result.GenerateAudio = CanvasVideoBooleanFromConstraint(spec.Options["videoGenerateAudio"], mapValue(defaults, "videoGenerateAudio"))
	if profile != nil && !result.GenerateAudio.Supported {
		result.GenerateAudio = VideoBooleanCapability{
			Supported: profile.GenerateAudio.Supported,
			Default:   profile.GenerateAudio.Default,
		}
	} else if profile != nil && result.GenerateAudio.Supported && mapValue(defaults, "videoGenerateAudio") == nil {
		result.GenerateAudio.Default = profile.GenerateAudio.Default
	}
	result.Watermark = CanvasVideoBooleanFromConstraint(spec.Options["videoWatermark"], mapValue(defaults, "videoWatermark"))
	if profile != nil && !result.Watermark.Supported {
		result.Watermark = VideoBooleanCapability{
			Supported: profile.Watermark.Supported,
			Default:   profile.Watermark.Default,
		}
	} else if profile != nil && result.Watermark.Supported && mapValue(defaults, "videoWatermark") == nil {
		result.Watermark.Default = profile.Watermark.Default
	}
}
