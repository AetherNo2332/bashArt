package app

// 视频节点的模型能力解析层。
//
// 目录层同时存在两种形态：渠道模型是带 `video` 包装的 ModelCapabilityConfig，
// 逻辑模型是扁平的 CapabilitySpec（值在 options.size / options.vquality /
// options.videoSeconds 下）。节点字段面、model_list 投影与创建期默认值必须读同一份
// 结果，否则同一模型会在三处得到不同的字段集合与默认值。

import (
	"fmt"
	"strconv"
	"strings"
	previs "yingce/backend/internal/canvas/previs"

	"yingce/backend/internal/canvas/agentadapter"
)

var dedupeStrings = agentadapter.DedupeStrings

type canvasVideoDurationCapability struct {
	Supported bool
	Selection string
	Min       int
	Max       int
	Step      int
	Values    []int
	Default   int
}

type canvasVideoBooleanCapability struct {
	Supported bool
	Default   bool
}

// canvasVideoNodeCapability 是一次「节点当前模型」的视频能力解析结果。
// Ratios 只保存语义 W:H；Resolutions 保留模型声明的原始标签（如 480p竖）。
type canvasVideoNodeCapability struct {
	Known             bool
	FixedScreenSpec   bool
	Ratios            []string
	DefaultRatio      string
	Resolutions       []string
	DefaultResolution string
	Duration          canvasVideoDurationCapability
	GenerateAudio     canvasVideoBooleanCapability
	Watermark         canvasVideoBooleanCapability
}

// videoCapability 从节点的 modelSelection 解析视频能力。模型缺失或未解析时返回
// Known=false，调用方保留静态字段全集（fail-open；生成时再报 model_required）。
func (p *cloudAgentNodeProjectionHost) videoCapability(node map[string]any) (canvasVideoNodeCapability, error) {
	resolved, err := p.generationCapability(node)
	if err != nil {
		return canvasVideoNodeCapability{}, err
	}
	if !resolved.known || resolved.mode != "video" {
		return canvasVideoNodeCapability{}, nil
	}
	return canvasVideoCapabilityFromSpec(resolved.spec, resolved.defaults, resolved.video), nil
}

func canvasVideoCapabilityFromSpec(spec CapabilitySpec, defaults map[string]any, profile *VideoCapabilityConfig) canvasVideoNodeCapability {
	result := canvasVideoNodeCapability{Known: true}
	result.FixedScreenSpec = profile != nil && profile.FixedScreenSpec != nil
	if !result.FixedScreenSpec {
		ratios := optionStringValues(spec.Options["size"])
		if len(ratios) == 0 && profile != nil {
			ratios = profile.Ratios
		}
		result.Ratios = canvasVideoSemanticRatios(ratios)
	}
	result.DefaultRatio = canvasVideoResolveRatio(result.Ratios,
		firstNonEmpty(mapStringValue(defaults, "size"), videoProfileDefaultRatio(profile)))

	resolutions := optionStringValues(spec.Options["vquality"])
	if len(resolutions) == 0 && profile != nil {
		resolutions = profile.Resolutions
	}
	result.Resolutions = dedupeStrings(resolutions)
	result.DefaultResolution = canvasVideoResolveResolution(result.Resolutions,
		firstNonEmpty(mapStringValue(defaults, "vquality"), videoProfileDefaultResolution(profile)))

	result.Duration = canvasVideoDurationFromConstraint(spec.Options["videoSeconds"], mapValue(defaults, "videoSeconds"))
	if profile != nil && !result.Duration.Supported {
		result.Duration = canvasVideoDurationFromProfile(profile.Duration)
	} else if profile != nil && result.Duration.Supported && mapValue(defaults, "videoSeconds") == nil {
		result.Duration.Default = canvasVideoClampDuration(result.Duration, profile.Duration.Default)
	}
	canvasVideoApplyBooleanCapabilities(&result, spec, defaults, profile)
	return result
}

// canvasVideoSemanticValues 是 model_list 的 video values 投影：同时接受渠道模型的
// `video` 包装与逻辑模型的扁平 CapabilitySpec。返回值键名与节点字段一致。
func canvasVideoSemanticValues(spec map[string]any) map[string]any {
	if spec == nil {
		return nil
	}
	values := map[string]any{}
	video, _ := spec["video"].(map[string]any)
	if video != nil {
		if ratios := canvasVideoSemanticRatios(canvasVideoStringValues(video["ratios"])); len(ratios) > 0 {
			values["aspectRatio"] = ratios
		}
		if resolutions := dedupeStrings(canvasVideoStringValues(video["resolutions"])); len(resolutions) > 0 {
			values["vquality"] = resolutions
		}
		if duration := canvasVideoSemanticDuration(video["duration"]); duration != nil {
			values["seconds"] = duration
		}
		if audio := canvasVideoSemanticAudio(video["generateAudio"]); audio != nil {
			values["generateAudio"] = audio
		}
		return values
	}

	options, _ := spec["options"].(map[string]any)
	if options == nil {
		options = spec
	}
	if size, _ := options["size"].(map[string]any); size != nil {
		if ratios := canvasVideoSemanticRatios(canvasVideoStringValues(size["values"])); len(ratios) > 0 {
			values["aspectRatio"] = ratios
		}
	}
	if quality, _ := options["vquality"].(map[string]any); quality != nil {
		if resolutions := dedupeStrings(canvasVideoStringValues(quality["values"])); len(resolutions) > 0 {
			values["vquality"] = resolutions
		}
	}
	if duration := canvasVideoSemanticDuration(options["videoSeconds"]); duration != nil {
		values["seconds"] = duration
	}
	if audio := canvasVideoSemanticAudio(options["videoGenerateAudio"]); audio != nil {
		values["generateAudio"] = audio
	}
	return values
}

func canvasVideoSemanticDuration(raw any) any {
	constraint, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	if values := canvasVideoIntValues(constraint["values"]); len(values) > 0 {
		return values
	}
	min, hasMin := canvasVideoNumber(constraint["min"])
	if !hasMin {
		return nil
	}
	entry := map[string]any{"min": min}
	if max, ok := canvasVideoNumber(constraint["max"]); ok {
		entry["max"] = max
	}
	if step, ok := canvasVideoNumber(constraint["step"]); ok {
		entry["step"] = step
	}
	return entry
}

func canvasVideoSemanticAudio(raw any) []string {
	constraint, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	if supported, _ := constraint["supported"].(bool); supported {
		return []string{"true", "false"}
	}
	for _, value := range canvasVideoBoolValues(constraint["values"]) {
		if value {
			return []string{"true", "false"}
		}
	}
	return nil
}

func canvasVideoDurationFromConstraint(constraint OptionConstraint, defaultValue any) canvasVideoDurationCapability {
	result := canvasVideoDurationCapability{}
	if values := optionIntValues(constraint); len(values) > 0 {
		result.Supported = true
		result.Selection = "enum"
		result.Values = values
		result.Default = canvasVideoIntValue(defaultValue, values[0])
		if !canvasVideoContainsInt(values, result.Default) {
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
	result.Step = canvasVideoIntValue(constraint.Step, 1)
	if result.Step < 1 {
		result.Step = 1
	}
	result.Default = canvasVideoIntValue(defaultValue, result.Min)
	result.Default = canvasVideoClampDuration(result, result.Default)
	return result
}

func canvasVideoDurationFromProfile(duration VideoDurationConfig) canvasVideoDurationCapability {
	if duration.Selection == "enum" && len(duration.Values) > 0 {
		return canvasVideoDurationCapability{
			Supported: true, Selection: "enum", Values: append([]int(nil), duration.Values...),
			Default: duration.Default,
		}
	}
	if duration.Min <= 0 || duration.Max <= 0 {
		return canvasVideoDurationCapability{}
	}
	step := duration.Step
	if step < 1 {
		step = 1
	}
	result := canvasVideoDurationCapability{
		Supported: true, Selection: "range", Min: duration.Min, Max: duration.Max, Step: step,
	}
	result.Default = canvasVideoClampDuration(result, duration.Default)
	return result
}

func canvasVideoBooleanFromConstraint(constraint OptionConstraint, defaultValue any) canvasVideoBooleanCapability {
	for _, value := range constraint.Values {
		if supported, ok := value.(bool); ok && supported {
			return canvasVideoBooleanCapability{Supported: true, Default: previs.BoolValue(defaultValue, false)}
		}
	}
	return canvasVideoBooleanCapability{}
}

func canvasVideoClampDuration(capability canvasVideoDurationCapability, seconds int) int {
	if !capability.Supported {
		return seconds
	}
	if capability.Selection == "enum" {
		if canvasVideoContainsInt(capability.Values, seconds) {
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

func canvasVideoDurationValid(capability canvasVideoDurationCapability, seconds int) bool {
	if !capability.Supported {
		return true
	}
	if capability.Selection == "enum" {
		return canvasVideoContainsInt(capability.Values, seconds)
	}
	if seconds < capability.Min || seconds > capability.Max {
		return false
	}
	return capability.Step <= 1 || (seconds-capability.Min)%capability.Step == 0
}

func canvasVideoResolveRatio(ratios []string, raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" || strings.EqualFold(value, "auto") {
		return ""
	}
	if ratio, ok := canvasVideoSemanticRatio(value); ok && containsString(ratios, ratio) {
		return ratio
	}
	return ""
}

func canvasVideoResolveResolution(resolutions []string, raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" || strings.EqualFold(value, "auto") {
		return ""
	}
	key := canvasVideoResolutionKey(value)
	for _, candidate := range resolutions {
		if canvasVideoResolutionKey(candidate) == key {
			return candidate
		}
	}
	return ""
}

func canvasVideoResolutionKey(value string) string {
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

// canvasVideoSemanticRatios 把模型声明的尺寸标签归成语义比例：`1280x720` → `16:9`，
// `720x1280` → `9:16`。已经是 W:H 的值原样保留（约分后），非比例值丢弃。
func canvasVideoSemanticRatios(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		ratio, ok := canvasVideoSemanticRatio(value)
		if !ok || seen[ratio] {
			continue
		}
		seen[ratio] = true
		result = append(result, ratio)
	}
	return result
}

func canvasVideoSemanticRatio(value string) (string, bool) {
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
	divisor := greatestCommonDivisor(width, height)
	return fmt.Sprintf("%d:%d", width/divisor, height/divisor), true
}

func greatestCommonDivisor(left, right int) int {
	for right != 0 {
		left, right = right, left%right
	}
	if left < 0 {
		return -left
	}
	return left
}

func optionStringValues(constraint OptionConstraint) []string {
	result := make([]string, 0, len(constraint.Values))
	for _, value := range constraint.Values {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			result = append(result, text)
		}
	}
	return result
}

func optionIntValues(constraint OptionConstraint) []int {
	result := make([]int, 0, len(constraint.Values))
	for _, value := range constraint.Values {
		if number, ok := canvasVideoNumber(value); ok {
			result = append(result, int(number))
		}
	}
	return result
}

func canvasVideoStringValues(raw any) []string {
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

func canvasVideoIntValues(raw any) []int {
	switch values := raw.(type) {
	case []int:
		return append([]int(nil), values...)
	case []any:
		result := make([]int, 0, len(values))
		for _, value := range values {
			if number, ok := canvasVideoNumber(value); ok {
				result = append(result, int(number))
			}
		}
		return result
	}
	return nil
}

func canvasVideoBoolValues(raw any) []bool {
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

func canvasVideoNumber(raw any) (float64, bool) {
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

// jsonNumber 是 encoding/json.Number 的窄接口，避免共享层直接依赖调用方的解码细节。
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

func canvasVideoIntValue(value any, fallback int) int {
	if number, ok := canvasVideoNumber(value); ok {
		return int(number)
	}
	return fallback
}

func videoProfileDefaultRatio(profile *VideoCapabilityConfig) string {
	if profile == nil {
		return ""
	}
	return profile.DefaultRatio
}

func videoProfileDefaultResolution(profile *VideoCapabilityConfig) string {
	if profile == nil {
		return ""
	}
	return profile.DefaultResolution
}

func canvasVideoContainsInt(values []int, want int) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func (p *cloudAgentNodeProjectionHost) videoAspectRatioRead(node map[string]any, value string) (string, bool) {
	video, err := p.videoCapability(node)
	if err != nil || !video.Known {
		return "", false
	}
	ratio, ok := canvasVideoSemanticRatio(value)
	if ok && containsString(video.Ratios, ratio) {
		return ratio, true
	}
	return "", false
}

func (p *cloudAgentNodeProjectionHost) videoAspectRatioWrite(node map[string]any, width, height float64) (string, error) {
	video, err := p.videoCapability(node)
	if err != nil {
		return "", err
	}
	if !video.Known {
		return normalizedAspectRatio(width, height), nil
	}
	if ratio, ok := acceptedSemanticRatio(video.Ratios, width, height); ok {
		return ratio, nil
	}
	return "", fmt.Errorf("当前模型不支持画幅比例 %s", normalizedAspectRatio(width, height))
}

// acceptedSemanticRatio 在语义比例候选里找与写入比例等价的那一条。
// 候选已由 canvasVideoSemanticRatios 约分，返回值因此是稳定的 W:H。
func acceptedSemanticRatio(ratios []string, width, height float64) (string, bool) {
	for _, ratio := range ratios {
		candidateWidth, candidateHeight, ok := parseAspectRatio(ratio)
		if ok && ratioEquivalent(width, height, candidateWidth, candidateHeight) {
			return ratio, true
		}
	}
	return "", false
}

func canvasVideoApplyBooleanCapabilities(result *canvasVideoNodeCapability, spec CapabilitySpec, defaults map[string]any, profile *VideoCapabilityConfig) {
	result.GenerateAudio = canvasVideoBooleanFromConstraint(spec.Options["videoGenerateAudio"], mapValue(defaults, "videoGenerateAudio"))
	if profile != nil && !result.GenerateAudio.Supported {
		result.GenerateAudio = canvasVideoBooleanCapability{
			Supported: profile.GenerateAudio.Supported,
			Default:   profile.GenerateAudio.Default,
		}
	} else if profile != nil && result.GenerateAudio.Supported && mapValue(defaults, "videoGenerateAudio") == nil {
		result.GenerateAudio.Default = profile.GenerateAudio.Default
	}
	result.Watermark = canvasVideoBooleanFromConstraint(spec.Options["videoWatermark"], mapValue(defaults, "videoWatermark"))
	if profile != nil && !result.Watermark.Supported {
		result.Watermark = canvasVideoBooleanCapability{
			Supported: profile.Watermark.Supported,
			Default:   profile.Watermark.Default,
		}
	} else if profile != nil && result.Watermark.Supported && mapValue(defaults, "videoWatermark") == nil {
		result.Watermark.Default = profile.Watermark.Default
	}
}
