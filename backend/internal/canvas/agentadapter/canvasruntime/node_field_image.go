package canvasruntime

// 图片节点的字段投影：比例、参数 schema 与参数袋的读/写归一。
// 模型能力本身由 canvasNodeGenerationCapability 解析，本文件只解释图片语义。

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

const (
	canvasNodeAspectRatioFieldPath = "metadata.generationSettings.options.size"
	canvasNodeImageParamsFieldPath = "metadata.generationSettings.options.imageParameters"
	// canvasNodeParamSchemaDescriptionRunes 只裁 schema 里的描述文本，不影响参数值。
	canvasNodeParamSchemaDescriptionRunes = 200
)

// canvasImageParameterExposure 是参数袋的中央暴露策略白名单。
//
// 模型 capability 只说明「这个参数存在」，不说明「Agent 该看见它」。新增参数必须
// 显式加进这张表；不在这里就一律不出现在 params.schema.json 与 params.json 投影中。
// 当前只放行透明背景：它是创作意图，且前端节点参数面板可见。
var canvasImageParameterExposure = map[string]bool{
	"transparentBackground": true,
}

// canvasImageNodeCapability 是图片字段面需要的模型能力视图。
type canvasImageNodeCapability struct {
	Known    bool
	Image    *ImageCapabilityConfig
	Spec     CapabilitySpec
	Defaults map[string]any
}

// imageCapability 复用统一的能力解析结果；不按 mode 过滤，图片参数投影对任何
// 能解析出能力的节点保持原有行为。
func (p *canvasNodeFieldProjection) imageCapability(node map[string]any) (canvasImageNodeCapability, error) {
	resolved, err := p.generationCapability(node)
	if err != nil {
		return canvasImageNodeCapability{}, err
	}
	if !resolved.known {
		return canvasImageNodeCapability{}, nil
	}
	return canvasImageNodeCapability{
		Known: true, Image: resolved.image, Spec: resolved.spec, Defaults: resolved.defaults,
	}, nil
}

func (p *canvasNodeFieldProjection) imageAspectRatioRead(node map[string]any, options map[string]any, value string, isRatio bool) (string, bool) {
	if isRatio {
		return value, true
	}
	capability, err := p.imageCapability(node)
	if err != nil || !capability.Known {
		return "", false
	}
	presets := capability.imageSizePresets()
	if len(presets) == 0 {
		return "", false
	}
	tier := strings.TrimSpace(stringValue(options["imageResolution"]))
	if preset, ok := generation.DeclaredImageSizePreset(presets, value, tier, ""); ok {
		return strings.TrimSpace(preset.Ratio), true
	}
	return "", false
}

func (p *canvasNodeFieldProjection) imageAspectRatioWrite(node map[string]any, width, height float64) (string, error) {
	capability, err := p.imageCapability(node)
	if err != nil {
		return "", err
	}
	if !capability.Known {
		// 还没选模型时无法按预设校验，但比例本身仍是合法创作意图：先按语法归一
		// 落库，等模型确定后读投影/生成再按能力解析。
		return normalizedAspectRatio(width, height), nil
	}
	if ratio, ok := capability.acceptedImageRatio(width, height); ok {
		return ratio, nil
	}
	return "", fmt.Errorf("当前模型不支持画幅比例 %s", normalizedAspectRatio(width, height))
}

// imageParamSchema 是 ParamSchema 的图片实现。
//
// 只保留 name/label/type/values/min/max/step/default/required/description；binding /
// encoding / pricing / models 与 enabled 一律不进 schema（它们是渠道与计价字段）。
// 旧 ImageCapabilityConfig.TransparentBackground.Supported 在无同名参数时合成一个
// boolean 参数，保证老线路仍能读到自己确实支持的创作开关。
func (p *canvasNodeFieldProjection) imageParamSchema(node map[string]any) ([]protocol.ImageParameter, error) {
	parameters := make([]protocol.ImageParameter, 0)
	capability, err := p.imageCapability(node)
	if err != nil {
		return nil, err
	}
	if !capability.Known {
		return parameters, nil
	}
	declared := map[string]bool{}
	for _, parameter := range capability.Spec.ImageParameters {
		declared[parameter.Name] = true
		if !parameter.IsEnabled() || !canvasImageParameterExposure[parameter.Name] {
			continue
		}
		parameters = append(parameters, canvasImageParameterSchemaEntry(parameter))
	}
	if !declared["transparentBackground"] && capability.legacyTransparentBackground() {
		parameters = append(parameters, protocol.ImageParameter{
			Name:        "transparentBackground",
			Label:       "透明背景",
			Type:        "boolean",
			Description: "生成透明背景图片",
			Default:     capability.legacyTransparentBackgroundDefault(),
		})
	}
	return parameters, nil
}

// canvasImageParameterSchemaDocument 是 params.schema.json 的稳定外框。
type canvasImageParameterSchemaDocument struct {
	Parameters []canvasImageParameterSchema `json:"parameters"`
}

type canvasImageParameterSchema struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Type        string   `json:"type"`
	Values      []any    `json:"values,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Step        *float64 `json:"step,omitempty"`
	Default     any      `json:"default,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Description string   `json:"description,omitempty"`
}

// imageParamSchemaJSON 是 ParamSchemaJSON 的图片实现。
func (p *canvasNodeFieldProjection) imageParamSchemaJSON(node map[string]any) (string, error) {
	parameters, err := p.imageParamSchema(node)
	if err != nil {
		return "", err
	}
	entries := make([]canvasImageParameterSchema, 0, len(parameters))
	for _, parameter := range parameters {
		entries = append(entries, canvasImageParameterSchema{
			Name:        parameter.Name,
			Label:       parameter.Label,
			Type:        parameter.Type,
			Values:      parameter.Values,
			Min:         parameter.Min,
			Max:         parameter.Max,
			Step:        parameter.Step,
			Default:     parameter.Default,
			Required:    parameter.Required,
			Description: truncateRunes(parameter.Description, canvasNodeParamSchemaDescriptionRunes),
		})
	}
	encoded, err := marshalJSONNoHTMLEscape(canvasImageParameterSchemaDocument{Parameters: entries})
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// imageParamRead 是 ParamRead 的图片实现。
func (p *canvasNodeFieldProjection) imageParamRead(node map[string]any) (map[string]any, error) {
	raw, err := readCanvasNodeRawImageParameters(node)
	if err != nil {
		return map[string]any{}, nil
	}
	schema, err := p.imageParamSchema(node)
	if err != nil {
		return map[string]any{}, nil
	}
	allowed := make(map[string]bool, len(schema))
	for _, parameter := range schema {
		allowed[parameter.Name] = true
	}
	filtered := make(map[string]any, len(schema))
	for name, value := range raw {
		if allowed[name] {
			filtered[name] = value
		}
	}
	return filtered, nil
}

// readCanvasNodeRawImageParameters 读完整参数袋，供写侧保留 Agent 不暴露的服务端参数。
func readCanvasNodeRawImageParameters(node map[string]any) (map[string]any, error) {
	metadata, _ := node["metadata"].(map[string]any)
	spec, _ := metadata["generationSettings"].(map[string]any)
	options, _ := spec["options"].(map[string]any)
	value, exists := options["imageParameters"]
	if !exists {
		value = metadata["imageParameters"]
	}
	switch value := value.(type) {
	case string:
		var parameters map[string]any
		if err := json.Unmarshal([]byte(value), &parameters); err != nil || parameters == nil {
			return map[string]any{}, nil
		}
		return parameters, nil
	case map[string]any:
		if value == nil {
			return map[string]any{}, nil
		}
		return value, nil
	default:
		return map[string]any{}, nil
	}
}

func (c canvasImageNodeCapability) imageSizePresets() []ImageSizePreset {
	if c.Image != nil && len(c.Image.Size.Presets) > 0 {
		return c.Image.Size.Presets
	}
	if c.Spec.ImageSize != nil && len(c.Spec.ImageSize.Presets) > 0 {
		return c.Spec.ImageSize.Presets
	}
	return nil
}

func (c canvasImageNodeCapability) legacyTransparentBackground() bool {
	if c.Image != nil {
		return c.Image.TransparentBackground.Supported
	}
	for _, value := range c.Spec.Options["transparentBackground"].Values {
		if supported, ok := value.(bool); ok && supported {
			return true
		}
	}
	return false
}

func (c canvasImageNodeCapability) legacyTransparentBackgroundDefault() bool {
	if c.Image != nil {
		return c.Image.TransparentBackground.Default
	}
	for _, value := range c.Spec.Options["transparentBackground"].Values {
		if supported, ok := value.(bool); ok && supported {
			return false
		}
	}
	return false
}

// canvasImageParameterSchemaEntry 把声明裁成 Agent schema 允许的字段集。
func canvasImageParameterSchemaEntry(parameter protocol.ImageParameter) protocol.ImageParameter {
	return protocol.ImageParameter{
		Name:        parameter.Name,
		Label:       parameter.Label,
		Type:        parameter.Type,
		Description: truncateRunes(parameter.Description, canvasNodeParamSchemaDescriptionRunes),
		Values:      parameter.Values,
		Min:         parameter.Min,
		Max:         parameter.Max,
		Step:        parameter.Step,
		Default:     parameter.Default,
		Required:    parameter.Required,
	}
}

// canvasImageAgentParameters 从目录层能力表里取出 Agent 可见的参数声明。
//
// model_list 的 values.params 与 params.schema.json 共用这一条过滤：enabled + 中央白名单。
// 渠道配置把参数放在 image.parameters，逻辑模型的 CapabilitySpec 放在 imageParameters，
// 两种形态都要认；模型作用域已由目录层按模型归一，这里不再重复过滤。
func canvasImageAgentParameters(image map[string]any) []protocol.ImageParameter {
	raw, ok := image["parameters"]
	if !ok {
		raw = image["imageParameters"]
	}
	if raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var declared []protocol.ImageParameter
	if json.Unmarshal(encoded, &declared) != nil {
		return nil
	}
	parameters := make([]protocol.ImageParameter, 0, len(declared))
	for _, parameter := range declared {
		if !parameter.IsEnabled() || !canvasImageParameterExposure[parameter.Name] {
			continue
		}
		parameters = append(parameters, canvasImageParameterSchemaEntry(parameter))
	}
	return parameters
}

// imageParamWrite 是 ParamWrite 的图片实现。
//
// 空对象表示清空；非空对象必须每个键都在 params.schema.json 里。校验复用生成侧的
// resolveImageParameterValues：未知键、类型不符、超出候选值 / 范围、缺必填项都在这里
// 拒绝，默认值同时补齐——落库对象与真正发给模型的参数完全同源。
func (p *canvasNodeFieldProjection) imageParamWrite(node map[string]any, values, base map[string]any, pruneHidden bool) (map[string]any, error) {
	raw, err := readCanvasNodeRawImageParameters(node)
	if err != nil {
		return nil, err
	}
	if base != nil {
		raw = base
	}
	capability, err := p.imageCapability(node)
	if err != nil {
		return nil, err
	}
	if !capability.Known {
		if len(values) == 0 {
			// 没有模型时没有可暴露的参数；清空动作保持落库参数袋原样。
			return raw, nil
		}
		return nil, fmt.Errorf("节点还没有可用的模型，无法校验 params")
	}
	schema, err := p.imageParamSchema(node)
	if err != nil {
		return nil, err
	}
	exposed := make(map[string]bool, len(schema))
	for _, parameter := range schema {
		exposed[parameter.Name] = true
	}
	resolved := map[string]any{}
	if len(values) > 0 {
		if len(schema) == 0 {
			return nil, fmt.Errorf("当前模型不支持 params 键：%s", strings.Join(sortedCanvasPatchKeys(values), "、"))
		}
		// 这里不接 resolveImageParameterIntent：schema 只含中央暴露白名单（当前仅
		// transparentBackground），ratio 在上面的「不支持 params 键」处已被拒。
		resolved, err = p.resolveImageParameterValues(schema, values)
		if err != nil {
			return nil, err
		}
	}
	// params.json 是完整替换语义，但只替换 Agent 暴露的那一层：落库里未被策略放行的
	// 参数（如 outputFormat）由服务端维护，写透明背景时不能顺手把它们抹掉。
	if pruneHidden {
		return resolved, nil
	}
	merged := make(map[string]any, len(raw)+len(resolved))
	for name, value := range raw {
		if !exposed[name] {
			merged[name] = value
		}
	}
	for name, value := range resolved {
		merged[name] = value
	}
	return merged, nil
}

// parseAspectRatio 解析 W:H（兼容全角冒号与空格），返回宽高数值。
func parseAspectRatio(raw string) (float64, float64, bool) {
	text := strings.ReplaceAll(raw, "：", ":")
	text = strings.TrimSpace(text)
	parts := strings.Split(text, ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	widthText := strings.TrimSpace(parts[0])
	heightText := strings.TrimSpace(parts[1])
	width, err := parsePositiveFloat(widthText)
	if err != nil {
		return 0, 0, false
	}
	height, err := parsePositiveFloat(heightText)
	if err != nil {
		return 0, 0, false
	}
	return width, height, true
}

func parsePositiveFloat(text string) (float64, error) {
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, err
	}
	if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("比例数值必须大于 0")
	}
	return value, nil
}

func normalizedAspectRatio(width, height float64) string {
	return strconv.FormatFloat(width, 'f', -1, 64) + ":" + strconv.FormatFloat(height, 'f', -1, 64)
}

// ratioEquivalent 用交叉相乘判断两个宽高比是否一致，容忍小数比例的浮点误差。
func ratioEquivalent(width, height, otherWidth, otherHeight float64) bool {
	left := width * otherHeight
	right := otherWidth * height
	scale := math.Max(math.Abs(left), math.Abs(right))
	if scale == 0 {
		return false
	}
	return math.Abs(left-right) <= scale*1e-9
}

func acceptedOptionRatio(constraint OptionConstraint, width, height float64) (string, bool) {
	for _, candidate := range constraint.Values {
		text, ok := candidate.(string)
		if !ok {
			continue
		}
		candidateWidth, candidateHeight, ok := parseAspectRatio(text)
		if !ok {
			continue
		}
		if ratioEquivalent(width, height, candidateWidth, candidateHeight) {
			return strings.TrimSpace(text), true
		}
	}
	return "", false
}

// acceptedImageRatio 在模型声明的 preset / size 候选里找与写入比例等价的那一条。
// 找到时返回模型声明的原字符串，保证落库值能再次被读投影反查到同一比例。
func (c canvasImageNodeCapability) acceptedImageRatio(width, height float64) (string, bool) {
	for _, preset := range c.imageSizePresets() {
		presetWidth, presetHeight, ok := parseAspectRatio(preset.Ratio)
		if ok && ratioEquivalent(width, height, presetWidth, presetHeight) {
			return strings.TrimSpace(preset.Ratio), true
		}
	}
	if ratio, ok := acceptedOptionRatio(c.Spec.Options["size"], width, height); ok {
		return ratio, true
	}
	if c.Image != nil {
		for _, candidate := range c.Image.Size.Values {
			candidateWidth, candidateHeight, ok := parseAspectRatio(candidate)
			if ok && ratioEquivalent(width, height, candidateWidth, candidateHeight) {
				return strings.TrimSpace(candidate), true
			}
		}
	}
	return "", false
}
