// 工作流字段取值：把用户在画布上的选择（尺寸、比例、时长、分辨率、提示词、种子）
// 解析成 RunningHub 节点可接受的具体值。
//
// 规则：显式值优先；其次按字段声明的选项/范围就近取值；都没有才用配置默认值。
// 尺寸类字段会按上游要求的步长取整，避免上游拒绝非法分辨率。

package workflow

import (
	cryptorand "crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"yingce/backend/internal/generation"
)

// ResolveWorkflowFieldValue 解析单个字段的提交值。present=false 表示没有可用
// 取值；必填字段的拒绝由调用方决定，未知来源直接报错（fail-closed）。
func ResolveWorkflowFieldValue(field generation.WorkflowField, files map[string]string, input generation.Input) (interface{}, bool, error) {
	source := NormalizeWorkflowFieldSource(field)
	if value, present, handled := resolveWorkflowAspectRatioDefault(field, source, input); handled {
		return value, present, nil
	}
	if source == "" {
		return resolveWorkflowStaticValue(field, input)
	}
	return resolveWorkflowMappedValue(field, source, files, input)
}

// resolveWorkflowAspectRatioDefault 兼容旧前端只写 Config.Size 的比例字段。
// 仅对非 1:1 的显式比例回填，避免没有动态参数时覆盖工作流自己的默认值。
func resolveWorkflowAspectRatioDefault(field generation.WorkflowField, source string, input generation.Input) (interface{}, bool, bool) {
	if source != "" || !strings.EqualFold(strings.TrimSpace(field.FieldName), "aspect_ratio") {
		return nil, false, false
	}
	requested := strings.TrimSpace(input.Config.Size)
	if requested != "" && !strings.EqualFold(WorkflowAspectRatio(requested), "1:1") {
		value := WorkflowAspectRatioValue(field, requested)
		if strings.TrimSpace(fmt.Sprint(value)) != "" {
			return value, true, true
		}
	}
	raw := strings.TrimSpace(workflowOptionString(firstNonNilWorkflowValue(field.FieldValue, field.Value)))
	if raw == "" {
		return nil, false, false
	}
	return WorkflowAspectRatioValue(field, raw), true, true
}

func resolveWorkflowStaticValue(field generation.WorkflowField, input generation.Input) (interface{}, bool, error) {
	if !field.RandomEnabled {
		if field.FieldValue != nil {
			return field.FieldValue, true, nil
		}
		if field.Value != nil {
			return field.Value, true, nil
		}
		return nil, false, nil
	}
	randomMax := field.Max
	if IsRunningHubInterface(input.Config.InterfaceType) && IsWorkflowSeedField(field.FieldName) {
		// RunningHub 的随机 Seed 按 uint32 传输，不能沿用 JavaScript 安全整数上限。
		const runningHubSeedMax int64 = 1<<32 - 1
		maxValue, err := workflowIntegerBound(field.Max, runningHubSeedMax)
		if err != nil {
			return nil, false, err
		}
		if maxValue > runningHubSeedMax {
			maxValue = runningHubSeedMax
		}
		randomMax = maxValue
	}
	value, err := randomWorkflowInteger(field.Min, randomMax)
	return value, err == nil, err
}

// workflowScalarSources 是“直接把画布字符串参数交给工作流”的来源表。
var workflowScalarSources = map[string]func(generation.Input) string{
	"prompt":         func(input generation.Input) string { return input.Prompt },
	"text":           func(input generation.Input) string { return input.Prompt },
	"positiveprompt": func(input generation.Input) string { return input.Prompt },
	"positive":       func(input generation.Input) string { return input.Prompt },
	"size":           func(input generation.Input) string { return input.Config.Size },
	"imagesize":      func(input generation.Input) string { return input.Config.Size },
	"quality":        func(input generation.Input) string { return input.Config.Quality },
	"count":          func(input generation.Input) string { return input.Config.Count },
	"batch":          func(input generation.Input) string { return input.Config.Count },
	"batchsize":      func(input generation.Input) string { return input.Config.Count },
	"videogenerateaudio": func(input generation.Input) string {
		return input.Config.VideoGenerateAudio
	},
	"generateaudio":  func(input generation.Input) string { return input.Config.VideoGenerateAudio },
	"videowatermark": func(input generation.Input) string { return input.Config.VideoWatermark },
	"watermark":      func(input generation.Input) string { return input.Config.VideoWatermark },
	"audioformat":    func(input generation.Input) string { return input.Config.AudioFormat },
	"systemprompt":   func(input generation.Input) string { return input.Config.SystemPrompt },
	"transparentbackground": func(input generation.Input) string {
		return input.Config.TransparentBackground
	},
	"audiovoice": func(input generation.Input) string { return input.Config.AudioVoice },
	"voice":      func(input generation.Input) string { return input.Config.AudioVoice },
	"audiospeed": func(input generation.Input) string { return input.Config.AudioSpeed },
	"audioinstructions": func(input generation.Input) string {
		return input.Config.AudioInstructions
	},
}

func resolveWorkflowMappedValue(field generation.WorkflowField, source string, files map[string]string, input generation.Input) (interface{}, bool, error) {
	key := normalizeWorkflowSourceKey(source)
	if accessor, ok := workflowScalarSources[key]; ok {
		value := accessor(input)
		return value, strings.TrimSpace(value) != "", nil
	}
	if value, present, ok := resolveWorkflowComputedValue(field, key, input); ok {
		return value, present, nil
	}
	return resolveWorkflowMediaValue(field, key, files, input)
}

// resolveWorkflowComputedValue 处理需要按模式、字段选项或尺寸表换算的来源。
func resolveWorkflowComputedValue(field generation.WorkflowField, key string, input generation.Input) (interface{}, bool, bool) {
	switch key {
	case "resolution":
		if strings.EqualFold(strings.TrimSpace(input.Mode), "video") {
			value := WorkflowVideoResolutionValue(field, input.Config.VQuality)
			return value, strings.TrimSpace(fmt.Sprint(value)) != "", true
		}
		return input.Config.Size, strings.TrimSpace(input.Config.Size) != "", true
	case "aspectratio", "ratio", "imageaspectratio", "imageratio", "videoaspectratio", "videoratio":
		value := WorkflowAspectRatioValue(field, input.Config.Size)
		return value, value != "", true
	case "sizewidth", "width", "imagewidth", "videowidth":
		value := workflowDimensionPart(input.Mode, input.Config.Size, input.Config.VQuality, 0)
		return value, value != "", true
	case "sizeheight", "height", "imageheight", "videoheight":
		value := workflowDimensionPart(input.Mode, input.Config.Size, input.Config.VQuality, 1)
		return value, value != "", true
	case "videoseconds", "duration":
		value := WorkflowVideoDurationValue(field, input.Config.VideoSeconds)
		return value, strings.TrimSpace(fmt.Sprint(value)) != "", true
	case "vquality", "videoquality":
		value := WorkflowVideoResolutionValue(field, input.Config.VQuality)
		return value, strings.TrimSpace(fmt.Sprint(value)) != "", true
	}
	return nil, false, false
}

func resolveWorkflowMediaValue(field generation.WorkflowField, key string, files map[string]string, input generation.Input) (interface{}, bool, error) {
	media, present, known := workflowMediaForSource(field, key, input)
	if !known {
		return nil, false, fmt.Errorf("不支持的工作流字段来源：%s", field.Source)
	}
	if !present {
		return nil, false, nil
	}
	name := files[media.ID]
	if name == "" {
		return nil, false, errors.New("工作流参考素材尚未上传")
	}
	return name, true, nil
}

// workflowMediaForSource 返回来源对应的参考素材；known=false 表示来源未知。
func workflowMediaForSource(field generation.WorkflowField, key string, input generation.Input) (generation.Media, bool, bool) {
	index := workflowFieldSourceIndex(field)
	switch key {
	case "referenceimage", "image", "referenceimages":
		return workflowIndexedMedia(input.ReferenceImages, index)
	case "referencevideo", "video", "referencevideos":
		return workflowIndexedMedia(input.ReferenceVideos, index)
	case "referenceaudio", "audio", "referenceaudios":
		return workflowIndexedMedia(input.ReferenceAudios, index)
	case "mask":
		if input.Mask == nil {
			return generation.Media{}, false, true
		}
		return *input.Mask, true, true
	default:
		return generation.Media{}, false, false
	}
}

func workflowIndexedMedia(items []generation.Media, index int) (generation.Media, bool, bool) {
	if index < 0 || index >= len(items) {
		return generation.Media{}, false, true
	}
	return items[index], true, true
}

func workflowFieldSourceIndex(field generation.WorkflowField) int {
	index := field.SourceIndex
	if field.ImageOrder > 0 {
		index = field.ImageOrder - 1
	}
	return index
}

func firstNonNilWorkflowValue(values ...interface{}) interface{} {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func workflowDimensionPart(mode string, size string, videoQuality string, index int) string {
	if index < 0 || index > 1 {
		return ""
	}
	if dimensions, ok := workflowPixelDimensions(size); ok {
		return strconv.Itoa(dimensions[index])
	}
	if strings.EqualFold(strings.TrimSpace(mode), "video") {
		dimensions, ok := workflowVideoDimensions(size, videoQuality)
		if !ok {
			return ""
		}
		return strconv.Itoa(dimensions[index])
	}
	dimensions, ok := workflowImageDimensions(size)
	if !ok {
		return ""
	}
	return strconv.Itoa(dimensions[index])
}

func workflowPixelDimensions(value string) ([2]int, bool) {
	var result [2]int
	normalized := strings.ToLower(strings.TrimSpace(value))
	if !strings.Contains(normalized, "x") {
		return result, false
	}
	parts := strings.FieldsFunc(normalized, func(r rune) bool { return r == 'x' || r == ' ' || r == ',' })
	if len(parts) != 2 {
		return result, false
	}
	for index, part := range parts {
		parsed, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || parsed <= 0 {
			return result, false
		}
		result[index] = parsed
	}
	return result, true
}

// WorkflowAspectRatio 归一化比例写法：剥离展示文案与清晰度后缀，像素尺寸按已知
// 比例就近匹配，匹配不到才用最大公约数化简。
func WorkflowAspectRatio(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	// RunningHub 的 ResolutionSelector 选项带有展示文案（例如
	// "9:16 (Portrait Widescreen)"），协议比较只需要比例前缀。
	if cut := strings.IndexAny(normalized, " ("); cut >= 0 {
		normalized = strings.TrimSpace(normalized[:cut])
	}
	for _, suffix := range []string{"-1k", "-2k", "-4k"} {
		if strings.HasSuffix(normalized, suffix) {
			normalized = strings.TrimSuffix(normalized, suffix)
			break
		}
	}
	if width, height, ok := workflowRatioParts(normalized); ok {
		divisor := workflowGreatestCommonDivisor(width, height)
		return fmt.Sprintf("%d:%d", width/divisor, height/divisor)
	}
	dimensions, ok := workflowPixelDimensions(normalized)
	if !ok {
		return ""
	}
	ratio := float64(dimensions[0]) / float64(dimensions[1])
	bestDifference := math.MaxFloat64
	best := [2]int{}
	for _, candidate := range workflowKnownAspectRatios() {
		expected := float64(candidate[0]) / float64(candidate[1])
		difference := math.Abs(ratio-expected) / expected
		if difference < bestDifference {
			bestDifference = difference
			best = candidate
		}
	}
	if bestDifference <= 0.03 {
		return fmt.Sprintf("%d:%d", best[0], best[1])
	}
	divisor := workflowGreatestCommonDivisor(dimensions[0], dimensions[1])
	return fmt.Sprintf("%d:%d", dimensions[0]/divisor, dimensions[1]/divisor)
}

func workflowKnownAspectRatios() [][2]int {
	return [][2]int{{1, 1}, {3, 2}, {2, 3}, {4, 3}, {3, 4}, {4, 5}, {5, 4}, {16, 9}, {9, 16}, {2, 1}, {1, 2}, {21, 9}}
}

// WorkflowAspectRatioValue 把画布比例映射到工作流声明的完整枚举值；没有枚举时
// 保留 auto/adaptive 这类真实模式，其余按归一化比例提交。
func WorkflowAspectRatioValue(field generation.WorkflowField, value string) string {
	raw := strings.TrimSpace(value)
	if options := workflowFieldAllowedOptions(field); len(options) > 0 {
		requested := WorkflowAspectRatio(raw)
		for _, option := range options {
			candidate := strings.TrimSpace(workflowOptionString(option))
			if candidate != "" && strings.EqualFold(WorkflowAspectRatio(candidate), requested) {
				return candidate
			}
		}
		if fallback := workflowFieldConfiguredDefault(field); fallback != "" {
			return fallback
		}
		return raw
	}
	// “auto/adaptive” 是工作流的真实模式，不应被画布当前像素尺寸反推成
	// 一个并不存在的比例；宽高字段仍按工作流自身的默认值或显式尺寸处理。
	if fallback := strings.TrimSpace(workflowFieldConfiguredDefault(field)); strings.EqualFold(fallback, "auto") || strings.EqualFold(fallback, "adaptive") {
		return fallback
	}
	return WorkflowAspectRatio(raw)
}

func workflowRatioParts(value string) (int, int, bool) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	width, widthErr := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, heightErr := strconv.Atoi(strings.TrimSpace(parts[1]))
	return width, height, widthErr == nil && heightErr == nil && width > 0 && height > 0
}

func workflowGreatestCommonDivisor(left int, right int) int {
	for right != 0 {
		left, right = right, left%right
	}
	if left <= 0 {
		return 1
	}
	return left
}

func workflowImageDimensions(value string) ([2]int, bool) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	preset := map[string][2]int{
		"1:1": {1024, 1024}, "3:2": {1536, 1024}, "2:3": {1024, 1536},
		"4:3": {1360, 1024}, "3:4": {1024, 1360}, "4:5": {1024, 1280}, "5:4": {1280, 1024},
		"16:9": {1824, 1024}, "9:16": {1024, 1824}, "2:1": {2048, 1024}, "1:2": {1024, 2048},
		"21:9": {2352, 1008}, "1:1-2k": {2048, 2048}, "16:9-2k": {2048, 1152},
		"9:16-2k": {1152, 2048}, "16:9-4k": {3840, 2160}, "9:16-4k": {2160, 3840},
	}
	if dimensions, ok := preset[normalized]; ok {
		return dimensions, true
	}
	ratio := WorkflowAspectRatio(normalized)
	widthRatio, heightRatio, ok := workflowRatioParts(ratio)
	if !ok {
		return [2]int{}, false
	}
	tier := "1k"
	if strings.HasSuffix(normalized, "-2k") {
		tier = "2k"
	} else if strings.HasSuffix(normalized, "-4k") {
		tier = "4k"
	}
	if tier == "1k" {
		if widthRatio >= heightRatio {
			return [2]int{workflowRoundToStep(1024*float64(widthRatio)/float64(heightRatio), 16), 1024}, true
		}
		return [2]int{1024, workflowRoundToStep(1024*float64(heightRatio)/float64(widthRatio), 16)}, true
	}
	longEdge := 2048
	if tier == "4k" {
		longEdge = 3840
	}
	if widthRatio >= heightRatio {
		return [2]int{longEdge, workflowRoundToStep(float64(longEdge)*float64(heightRatio)/float64(widthRatio), 16)}, true
	}
	return [2]int{workflowRoundToStep(float64(longEdge)*float64(widthRatio)/float64(heightRatio), 16), longEdge}, true
}

func workflowVideoDimensions(size string, quality string) ([2]int, bool) {
	ratio := WorkflowAspectRatio(size)
	widthRatio, heightRatio, ok := workflowRatioParts(ratio)
	shortEdge := workflowVideoResolutionPixels(quality)
	if !ok || shortEdge <= 0 {
		return [2]int{}, false
	}
	if widthRatio >= heightRatio {
		return [2]int{workflowRoundToStep(float64(shortEdge)*float64(widthRatio)/float64(heightRatio), 2), shortEdge}, true
	}
	return [2]int{shortEdge, workflowRoundToStep(float64(shortEdge)*float64(heightRatio)/float64(widthRatio), 2)}, true
}

func workflowRoundToStep(value float64, step int) int {
	if step <= 1 {
		return int(math.Round(value))
	}
	return int(math.Round(value/float64(step))) * step
}

func workflowVideoResolutionPixels(value string) int {
	normalized := strings.ToLower(strings.TrimSpace(value))
	switch normalized {
	case "low":
		return 480
	case "auto", "default", "medium", "high":
		return 720
	case "2k":
		return 1440
	case "4k":
		return 2160
	}
	parsed, err := strconv.Atoi(strings.TrimSuffix(normalized, "p"))
	if err != nil || parsed <= 0 {
		return 0
	}
	return parsed
}

// WorkflowVideoResolutionValue 把画布画质映射到工作流声明值：有枚举只接受枚举，
// 无枚举时按数值范围/步长归整。
func WorkflowVideoResolutionValue(field generation.WorkflowField, value string) interface{} {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return ""
	}
	if len(field.Options) > 0 {
		return workflowOptionMatchedValue(field, raw, normalizeWorkflowResolutionToken)
	}
	if numeric := workflowNumericResolutionValue(field, raw); numeric != nil {
		return numeric
	}
	if fallback := workflowFieldConfiguredDefault(field); fallback != "" && !workflowResolutionShapeCompatible(fallback, raw) {
		return fallback
	}
	return raw
}

// WorkflowVideoDurationValue 与分辨率同构：枚举优先，其次数值归整。
func WorkflowVideoDurationValue(field generation.WorkflowField, value string) interface{} {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return ""
	}
	if len(field.Options) > 0 {
		return workflowOptionMatchedValue(field, raw, normalizeWorkflowDurationToken)
	}
	if numeric := workflowNumericResolutionValue(field, raw); numeric != nil {
		return numeric
	}
	if fallback := workflowFieldConfiguredDefault(field); fallback != "" && !workflowResolutionShapeCompatible(fallback, raw) {
		return fallback
	}
	return raw
}

// workflowOptionMatchedValue 只在枚举内匹配；画布别称落不到枚举时保留工作流默认值，
// 不把普通模型别名硬塞给工作流。
func workflowOptionMatchedValue(field generation.WorkflowField, raw string, token func(string) string) interface{} {
	requested := token(raw)
	for _, option := range field.Options {
		candidate := strings.TrimSpace(workflowOptionString(option))
		if candidate != "" && token(candidate) == requested {
			return candidate
		}
	}
	fallback := workflowFieldConfiguredDefault(field)
	if fallback == "" {
		return raw
	}
	for _, option := range field.Options {
		candidate := strings.TrimSpace(workflowOptionString(option))
		if candidate != "" && token(candidate) == token(fallback) {
			return candidate
		}
	}
	return fallback
}

func normalizeWorkflowDurationToken(value string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(value, "s"), "秒")))
}

func workflowFieldConfiguredDefault(field generation.WorkflowField) string {
	value := field.FieldValue
	if value == nil {
		value = field.Value
	}
	if value == nil {
		return ""
	}
	return strings.TrimSpace(workflowOptionString(value))
}

func normalizeWorkflowResolutionToken(value string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(value, "p"), "P")))
}

func workflowNumericValue(value string) *float64 {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(value, "p"), "P")), 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return nil
	}
	return &parsed
}

func workflowResolutionShapeCompatible(defaultValue string, requested string) bool {
	defaultNumeric := workflowNumericValue(defaultValue)
	requestedNumeric := workflowNumericValue(requested)
	if defaultNumeric != nil && requestedNumeric != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(defaultValue), strings.TrimSpace(requested))
}

func workflowNumericResolutionValue(field generation.WorkflowField, raw string) interface{} {
	parsed := workflowNumericValue(raw)
	if parsed == nil {
		return nil
	}
	min, minOK := workflowNumericBound(field.Min)
	max, maxOK := workflowNumericBound(field.Max)
	step, stepOK := workflowNumericBound(field.Step)
	if !minOK && !maxOK && !stepOK && !strings.EqualFold(strings.TrimSpace(field.FieldType), "NUMBER") {
		return nil
	}
	value := *parsed
	if minOK && value < min {
		value = min
	}
	if maxOK && value > max {
		value = max
	}
	if stepOK && step > 0 {
		anchor := min
		if !minOK {
			anchor = 0
		}
		value = anchor + math.Round((value-anchor)/step)*step
	}
	if strings.EqualFold(strings.TrimSpace(field.FieldType), "NUMBER") && math.Trunc(value) == value {
		return int64(value)
	}
	return value
}

// IsWorkflowSeedField 判断字段是否为随机种子。
func IsWorkflowSeedField(value string) bool {
	normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.TrimSpace(value)))
	return normalized == "seed" || strings.HasSuffix(normalized, "seed") || strings.Contains(normalized, "noiseseed")
}

func randomWorkflowInteger(rawMin interface{}, rawMax interface{}) (int64, error) {
	const defaultMax int64 = 9007199254740991
	minValue, err := workflowIntegerBound(rawMin, 0)
	if err != nil {
		return 0, err
	}
	maxValue, err := workflowIntegerBound(rawMax, defaultMax)
	if err != nil {
		return 0, err
	}
	if maxValue < minValue {
		return 0, errors.New("工作流随机值最大值不能小于最小值")
	}
	rangeSize := new(big.Int).Sub(big.NewInt(maxValue), big.NewInt(minValue))
	rangeSize.Add(rangeSize, big.NewInt(1))
	offset, err := cryptorand.Int(cryptorand.Reader, rangeSize)
	if err != nil {
		return 0, fmt.Errorf("生成工作流随机值失败：%w", err)
	}
	return new(big.Int).Add(offset, big.NewInt(minValue)).Int64(), nil
}

func workflowIntegerBound(value interface{}, fallback int64) (int64, error) {
	if value == nil || strings.TrimSpace(fmt.Sprint(value)) == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(value)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("工作流随机值范围不是有效整数：%v", value)
	}
	return parsed, nil
}
