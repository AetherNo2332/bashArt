package legacymedia

import (
	"strconv"
	"strings"
	"yingce/backend/internal/generation"
)

func ImageQualitySupported(profile *generation.ImageCapabilityConfig) bool {
	return profile == nil || profile.Quality.Supported
}

func ImageTransparentBackgroundSupported(profile *generation.ImageCapabilityConfig) bool {
	return profile == nil || profile.TransparentBackground.Supported
}

func ImageSizeParameter(profile *generation.ImageCapabilityConfig, value string) (string, string) {
	if profile == nil {
		return "size", generation.NormalizePixelSize(value)
	}
	value = strings.TrimSpace(value)
	if strings.EqualFold(value, "auto") {
		return "", ""
	}
	if value == "" {
		value = strings.TrimSpace(profile.Size.Default)
	}
	switch profile.Size.Parameter {
	case "size":
		return "size", generation.NormalizePixelSize(value)
	case "aspect_ratio":
		return "aspect_ratio", generation.NormalizeImageAspectRatio(value)
	default:
		return "", ""
	}
}

func ImageSizeParameterWithTier(profile *generation.ImageCapabilityConfig, size string, resolution string) (string, string) {
	value := strings.TrimSpace(size)
	tier := generation.DeclaredImageResolutionTier(resolution)
	if profile != nil && tier != "" && profile.Size.Parameter == "size" && (value == "" || strings.EqualFold(value, "auto")) {
		ratio := ""
		defaultValue := strings.TrimSpace(profile.Size.Default)
		for _, preset := range profile.Size.Presets {
			if preset.Size == defaultValue || generation.NormalizeDeclaredImageRatio(preset.Ratio) == generation.NormalizeDeclaredImageRatio(defaultValue) {
				ratio = generation.NormalizeDeclaredImageRatio(preset.Ratio)
				break
			}
		}
		for _, preset := range profile.Size.Presets {
			if strings.EqualFold(strings.TrimSpace(preset.Tier), tier) && ratio != "" && generation.NormalizeDeclaredImageRatio(preset.Ratio) == ratio {
				return "size", preset.Size
			}
		}
		for _, preset := range profile.Size.Presets {
			if strings.EqualFold(strings.TrimSpace(preset.Tier), tier) {
				return "size", preset.Size
			}
		}
	}
	return ImageSizeParameter(profile, size)
}

func ImageDimensionGCD(left int, right int) int {
	for right != 0 {
		left, right = right, left%right
	}
	if left < 1 {
		return 1
	}
	return left
}

func NormalizeVideoSize(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "auto" {
		return ""
	}
	if strings.Contains(value, "x") {
		return value
	}
	if value == "9:16" || value == "2:3" || value == "3:4" {
		return "720x1280"
	}
	return "1280x720"
}

func IsAutomaticVideoResolution(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto", "default", "medium", "high":
		return true
	default:
		return false
	}
}

func NormalizeSeedanceDuration(value string) int {
	if strings.TrimSpace(value) == "-1" {
		return -1
	}
	seconds, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || seconds <= 0 {
		return 5
	}
	return seconds
}

func NormalizeSeedanceVideosDuration(value string) int {
	return NormalizeSeedanceDuration(value)
}

func NormalizeSeedanceRatio(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "auto" || value == "adaptive" {
		return "adaptive"
	}
	switch value {
	case "16:9", "9:16", "1:1", "4:3", "3:4", "21:9":
		return value
	default:
		return "adaptive"
	}
}

func NormalizeSeedanceVideosRatio(value string) string {
	ratio := NormalizeSeedanceRatio(value)
	if ratio == "adaptive" {
		return "16:9"
	}
	return ratio
}

func NormalizeSeedanceResolution(value string, model string) string {
	resolution := strings.TrimSuffix(strings.TrimSpace(value), "p")
	if strings.EqualFold(resolution, "4k") {
		resolution = "2160"
	}
	switch resolution {
	case "480", "720", "1080", "2160":
	default:
		if value == "low" {
			resolution = "480"
		} else {
			resolution = "720"
		}
	}
	if strings.Contains(strings.ToLower(model), "fast") && (resolution == "1080" || resolution == "2160") {
		resolution = "720"
	}
	return resolution + "p"
}

func ParseFloat(value string, fallback float64) float64 {
	number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || number == 0 {
		return fallback
	}
	return number
}
