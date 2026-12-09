package canvasruntime

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/previs"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

var dedupeStrings = agentadapter.DedupeStrings

type VideoDurationCapability struct {
	Supported bool
	Selection string
	Min       int
	Max       int
	Step      int
	Values    []int
	Default   int
}

type VideoBooleanCapability struct {
	Supported bool
	Default   bool
}

type VideoNodeCapability struct {
	Known             bool
	FixedScreenSpec   bool
	Ratios            []string
	DefaultRatio      string
	Resolutions       []string
	DefaultResolution string
	Duration          VideoDurationCapability
	GenerateAudio     VideoBooleanCapability
	Watermark         VideoBooleanCapability
}

func canvasVideoCapabilityFromSpec(spec generation.CapabilitySpec, defaults map[string]any, profile *generation.VideoCapabilityConfig) VideoNodeCapability {
	result := VideoNodeCapability{Known: true}
	result.FixedScreenSpec = profile != nil && profile.FixedScreenSpec != nil
	if !result.FixedScreenSpec {
		ratios := OptionStringValues(spec.Options["size"])
		if len(ratios) == 0 && profile != nil {
			ratios = profile.Ratios
		}
		result.Ratios = CanvasVideoSemanticRatios(ratios)
	}
	result.DefaultRatio = CanvasVideoResolveRatio(result.Ratios,
		kernel.FirstNonEmpty(mapStringValue(defaults, "size"), VideoProfileDefaultRatio(profile)))

	resolutions := OptionStringValues(spec.Options["vquality"])
	if len(resolutions) == 0 && profile != nil {
		resolutions = profile.Resolutions
	}
	result.Resolutions = dedupeStrings(resolutions)
	result.DefaultResolution = CanvasVideoResolveResolution(result.Resolutions,
		kernel.FirstNonEmpty(mapStringValue(defaults, "vquality"), VideoProfileDefaultResolution(profile)))

	result.Duration = CanvasVideoDurationFromConstraint(spec.Options["videoSeconds"], mapValue(defaults, "videoSeconds"))
	if profile != nil && !result.Duration.Supported {
		result.Duration = CanvasVideoDurationFromProfile(profile.Duration)
	} else if profile != nil && result.Duration.Supported && mapValue(defaults, "videoSeconds") == nil {
		result.Duration.Default = CanvasVideoClampDuration(result.Duration, profile.Duration.Default)
	}
	canvasVideoApplyBooleanCapabilities(&result, spec, defaults, profile)
	return result
}

func CanvasVideoSemanticDuration(raw any) any {
	constraint, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	if values := CanvasVideoIntValues(constraint["values"]); len(values) > 0 {
		return values
	}
	min, hasMin := CanvasVideoNumber(constraint["min"])
	if !hasMin {
		return nil
	}
	entry := map[string]any{"min": min}
	if max, ok := CanvasVideoNumber(constraint["max"]); ok {
		entry["max"] = max
	}
	if step, ok := CanvasVideoNumber(constraint["step"]); ok {
		entry["step"] = step
	}
	return entry
}

func CanvasVideoSemanticAudio(raw any) []string {
	constraint, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	if supported, _ := constraint["supported"].(bool); supported {
		return []string{"true", "false"}
	}
	for _, value := range CanvasVideoBoolValues(constraint["values"]) {
		if value {
			return []string{"true", "false"}
		}
	}
	return nil
}

func CanvasVideoDurationFromConstraint(constraint generation.OptionConstraint, defaultValue any) VideoDurationCapability {
	result := VideoDurationCapability{}
	if values := OptionIntValues(constraint); len(values) > 0 {
		result.Supported = true
		result.Selection = "enum"
		result.Values = values
		result.Default = CanvasVideoIntValue(defaultValue, values[0])
		if !CanvasVideoContainsInt(values, result.Default) {
			result.Default = values[0]
		}
		return result
	}
	if constraint.Min == nil || constraint.Max == nil {
		return result
	}
	result.Supported = true
	result.Selection = "range"
	result.Min = int(*constraint.Min)
	result.Max = int(*constraint.Max)
	result.Step = CanvasVideoIntValue(constraint.Step, 1)
	if result.Step < 1 {
		result.Step = 1
	}
	result.Default = CanvasVideoIntValue(defaultValue, result.Min)
	result.Default = CanvasVideoClampDuration(result, result.Default)
	return result
}

func CanvasVideoDurationFromProfile(duration generation.VideoDurationConfig) VideoDurationCapability {
	if duration.Selection == "enum" && len(duration.Values) > 0 {
		return VideoDurationCapability{
			Supported: true, Selection: "enum", Values: append([]int(nil), duration.Values...),
			Default: duration.Default,
		}
	}
	if duration.Min <= 0 || duration.Max <= 0 {
		return VideoDurationCapability{}
	}
	step := duration.Step
	if step < 1 {
		step = 1
	}
	result := VideoDurationCapability{
		Supported: true, Selection: "range", Min: duration.Min, Max: duration.Max, Step: step,
	}
	result.Default = CanvasVideoClampDuration(result, duration.Default)
	return result
}

func CanvasVideoBooleanFromConstraint(constraint generation.OptionConstraint, defaultValue any) VideoBooleanCapability {
	for _, value := range constraint.Values {
		if supported, ok := value.(bool); ok && supported {
			return VideoBooleanCapability{Supported: true, Default: previs.BoolValue(defaultValue, false)}
		}
	}
	return VideoBooleanCapability{}
}

func CanvasVideoClampDuration(capability VideoDurationCapability, seconds int) int {
	if !capability.Supported {
		return seconds
	}
	if capability.Selection == "enum" {
		if CanvasVideoContainsInt(capability.Values, seconds) {
			return seconds
		}
		if len(capability.Values) > 0 {
			return capability.Values[0]
		}
		return seconds
	}
	if seconds < capability.Min {
		return capability.Min
	}
	if seconds > capability.Max {
		return capability.Max
	}
	offset := seconds - capability.Min
	if capability.Step > 1 && offset%capability.Step != 0 {
		seconds = capability.Min + (offset/capability.Step)*capability.Step
	}
	return seconds
}

func CanvasVideoDurationValid(capability VideoDurationCapability, seconds int) bool {
	if !capability.Supported {
		return true
	}
	if capability.Selection == "enum" {
		return CanvasVideoContainsInt(capability.Values, seconds)
	}
	if seconds < capability.Min || seconds > capability.Max {
		return false
	}
	return capability.Step <= 1 || (seconds-capability.Min)%capability.Step == 0
}

func CanvasVideoResolveRatio(ratios []string, raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" || strings.EqualFold(value, "auto") {
		return ""
	}
	if ratio, ok := CanvasVideoSemanticRatio(value); ok && slices.Contains(ratios, ratio) {
		return ratio
	}
	return ""
}

func CanvasVideoResolveResolution(resolutions []string, raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" || strings.EqualFold(value, "auto") {
		return ""
	}
	key := CanvasVideoResolutionKey(value)
	for _, candidate := range resolutions {
		if CanvasVideoResolutionKey(candidate) == key {
			return candidate
		}
	}
	return ""
}

func CanvasVideoResolutionKey(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "2k":
		return "1440"
	case "4k":
		return "2160"
	}
	if strings.HasSuffix(value, "p") {
		prefix := strings.TrimSuffix(value, "p")
		if _, err := strconv.Atoi(prefix); err == nil {
			return prefix
		}
	}
	return value
}

func CanvasVideoSemanticRatios(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		ratio, ok := CanvasVideoSemanticRatio(value)
		if !ok || seen[ratio] {
			continue
		}
		seen[ratio] = true
		result = append(result, ratio)
	}
	return result
}

func CanvasVideoSemanticRatio(value string) (string, bool) {
	text := strings.ToLower(strings.TrimSpace(value))
	text = strings.ReplaceAll(text, "×", "x")
	text = strings.ReplaceAll(text, " ", "")
	separator := ":"
	if strings.Contains(text, "x") {
		separator = "x"
	}
	parts := strings.Split(text, separator)
	if len(parts) != 2 {
		return "", false
	}
	width, err := strconv.Atoi(parts[0])
	if err != nil || width <= 0 {
		return "", false
	}
	height, err := strconv.Atoi(parts[1])
	if err != nil || height <= 0 {
		return "", false
	}
	divisor := GreatestCommonDivisor(width, height)
	return fmt.Sprintf("%d:%d", width/divisor, height/divisor), true
}
