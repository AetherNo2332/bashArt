package logicalmodel

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// ApplySource maps one authoritative system channel model into the logical
// model request. The caller supplies already-derived capability facts so this
// package does not depend on the application protocol registry.
func ApplySource(req *LogicalModelRequest, source model.ChannelModel, spec CapabilitySpec, defaults map[string]any, creating bool) string {
	if req == nil {
		return generation.NormalizeCapability(source.Capability)
	}
	if len(req.Routes) == 0 {
		req.CapabilitySpec = spec
		req.DefaultOptions = cloneOptions(defaults)
		req.Routes = []LogicalRouteRequest{{ChannelModelID: source.ID, Enabled: true, Priority: 100, Weight: 100}}
	}
	req.PricePolicy = "channel"
	req.BillingMode = "fixed_request"
	req.UnitPriceMicrocredits = 0
	req.InputPriceMicrocredits = 0
	req.OutputPriceMicrocredits = 0
	req.CachedPriceMicrocredits = 0
	req.CacheWritePriceMicrocredits = 0
	if creating {
		req.Enabled = source.Enabled && HasActivePriceTier(source)
	}
	return generation.NormalizeCapability(source.Capability)
}

func cloneOptions(options map[string]any) map[string]any {
	if options == nil {
		return nil
	}
	result := make(map[string]any, len(options))
	for key, value := range options {
		result[key] = value
	}
	return result
}

func sourceChannelID(raw string) string {
	return strings.TrimSpace(raw)
}

func NormalizeLogicalDefaults(spec CapabilitySpec, defaults map[string]any) (map[string]any, error) {
	if spec.Capability == "image" && spec.ImageParameters != nil {
		parameters := append([]protocol.ImageParameter(nil), spec.ImageParameters...)
		for index := range parameters {
			parameters[index].Required = false
		}
		if _, err := resolveImageParameterValues(parameters, defaults); err != nil {
			return nil, err
		}
	}
	result := make(map[string]any, len(defaults))
	for rawName, value := range defaults {
		name := generation.CanonicalModelOptionName(spec.Capability, rawName)
		if _, exists := result[name]; exists {
			return nil, kernel.BadAuthRequest("默认参数存在重复别名：" + name)
		}
		constraint, ok := spec.Options[name]
		if !ok || !generation.MatchOptionConstraint(name, constraint, value) {
			return nil, kernel.BadAuthRequest("默认参数 " + name + " 不在前台模型能力范围内")
		}
		if generation.NormalizedScalar(value) == "*" {
			value = firstConcreteConstraintValue(value, constraint)
		}
		result[name] = value
	}
	return result, nil
}

func firstConcreteConstraintValue(current any, constraint OptionConstraint) any {
	for _, candidate := range constraint.Values {
		if generation.NormalizedScalar(candidate) != "*" {
			return candidate
		}
	}
	return current
}

func DecodeLogicalDefaults(raw string, spec CapabilitySpec) (map[string]any, error) {
	defaults := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &defaults); err != nil {
		return nil, err
	}
	if spec.Capability == "image" && spec.ImageParameters != nil {
		defaults = mergeImageParameterDefaults(spec.ImageParameters, defaults)
	}
	return NormalizeLogicalDefaults(spec, defaults)
}

func mergeImageParameterDefaults(parameters []protocol.ImageParameter, defaults map[string]any) map[string]any {
	current := generation.ImageParameterDefaults(parameters)
	for _, parameter := range parameters {
		if value, ok := defaults[parameter.Name]; ok && parameter.IsEnabled() && parameter.Accepts(generation.ImageParameterValue(parameter, value)) {
			current[parameter.Name] = generation.ImageParameterValue(parameter, value)
		}
	}
	return current
}

func resolveImageParameterValues(parameters []protocol.ImageParameter, values map[string]any) (map[string]any, error) {
	result, violation := resolveImageParameterValuesDetailed(parameters, values)
	if violation != nil {
		return nil, kernel.BadAuthRequest(violation.Message)
	}
	return result, nil
}

type imageParameterViolation struct {
	Field   string
	Issue   string
	Message string
}

func resolveImageParameterValuesDetailed(parameters []protocol.ImageParameter, values map[string]any) (map[string]any, *imageParameterViolation) {
	allowed := enabledImageParameters(parameters)
	result := generation.ImageParameterDefaults(parameters)
	for name, value := range values {
		parameter, ok := allowed[name]
		if !ok {
			return nil, &imageParameterViolation{
				Field: name, Issue: "unsupported_value",
				Message: "当前图片模型未启用参数：" + name,
			}
		}
		value = generation.ImageParameterValue(parameter, value)
		if !parameter.Accepts(value) {
			return nil, &imageParameterViolation{
				Field: parameter.Name, Issue: "unsupported_value",
				Message: imageParameterUnsupportedMessage(parameter),
			}
		}
		value = parameter.CanonicalValue(value)
		if value != nil && value != "" {
			result[name] = value
		}
	}
	for _, parameter := range parameters {
		if parameter.IsEnabled() && parameter.Required && (result[parameter.Name] == nil || result[parameter.Name] == "") {
			return nil, &imageParameterViolation{
				Field: parameter.Name, Issue: "required",
				Message: "请填写图片参数：" + parameter.Label,
			}
		}
	}
	return result, nil
}

func enabledImageParameters(parameters []protocol.ImageParameter) map[string]protocol.ImageParameter {
	result := make(map[string]protocol.ImageParameter)
	for _, parameter := range parameters {
		if parameter.IsEnabled() {
			result[parameter.Name] = parameter
		}
	}
	return result
}

func imageParameterUnsupportedMessage(parameter protocol.ImageParameter) string {
	message := "图片参数超出支持范围：" + parameter.Label
	if len(parameter.Values) > 0 {
		values := make([]string, 0, min(len(parameter.Values), 12))
		for _, value := range parameter.Values[:min(len(parameter.Values), 12)] {
			values = append(values, fmt.Sprint(value))
		}
		message += "；支持值：" + strings.Join(values, "、")
		if len(parameter.Values) > len(values) {
			message += "等"
		}
	} else if parameter.Min != nil || parameter.Max != nil {
		message += fmt.Sprintf("；范围：%s-%s", imageParameterBound(parameter.Min), imageParameterBound(parameter.Max))
	}
	if parameter.Default != nil {
		message += "；默认值：" + fmt.Sprint(parameter.Default)
	}
	if parameter.Binding == "aspectRatio" && parameter.Encoding == "pixels" {
		message += "；若使用比例，按 model_list 的 imageSize.presets 选择对应像素尺寸"
	}
	return message
}

func imageParameterBound(value *float64) string {
	if value == nil {
		return "不限"
	}
	return strconv.FormatFloat(*value, 'f', -1, 64)
}

type NormalizeConfigFunc func(capability string, protocol string, modelName string, config *generation.ModelCapabilityConfig) (*generation.ModelCapabilityConfig, error)

func ChannelModelCapabilitySpec(channelModel model.ChannelModel, normalize NormalizeConfigFunc) (CapabilitySpec, error) {
	config, err := generation.DecodeModelCapabilityConfig(channelModel.CapabilityConfigJSON)
	if err != nil {
		return CapabilitySpec{}, kernel.BadAuthRequest("渠道模型能力配置无效，请先修复渠道模型")
	}
	if config != nil && normalize != nil {
		config, err = normalize(
			generation.NormalizeCapability(channelModel.Capability),
			string(channelModel.Protocol),
			firstNonEmpty(channelModel.ProviderModelKey, channelModel.ModelKey),
			config,
		)
		if err != nil {
			return CapabilitySpec{}, err
		}
	}
	spec, err := generation.CapabilitySpecFromModelCapabilityConfig(config, generation.NormalizeCapability(channelModel.Capability))
	if err != nil {
		return CapabilitySpec{}, err
	}
	return CapabilitySpecWithPriceTiers(spec, channelModel), nil
}

// CapabilitySpecWithPriceTiers restricts video choices to enabled and priced
// tiers while preserving wildcard semantics for unconstrained dimensions.
func CapabilitySpecWithPriceTiers(spec CapabilitySpec, channelModel model.ChannelModel) CapabilitySpec {
	tiers := pricedVideoTiers(spec, channelModel)
	if len(tiers) == 0 {
		return spec
	}
	result := cloneSpecOptions(spec)
	resolutions, durations, flags := tierConstraints(tiers)
	applyResolutionConstraint(&result, channelModel.Protocol, resolutions, flags.resolutionWildcard)
	applyDurationConstraint(&result, durations, flags.durationWildcard)
	return result
}

func pricedVideoTiers(spec CapabilitySpec, channelModel model.ChannelModel) []model.ChannelModelPriceTier {
	if generation.NormalizeCapability(spec.Capability) != "video" || len(channelModel.PriceTiers) == 0 {
		return nil
	}
	tiers := make([]model.ChannelModelPriceTier, 0, len(channelModel.PriceTiers))
	for _, tier := range channelModel.PriceTiers {
		if tier.Enabled && tier.PriceConfigured {
			tiers = append(tiers, tier)
		}
	}
	return tiers
}

type tierConstraintFlags struct {
	resolutionWildcard bool
	durationWildcard   bool
}

func tierConstraints(tiers []model.ChannelModelPriceTier) ([]any, []any, tierConstraintFlags) {
	resolutions := make([]any, 0, len(tiers))
	durations := make([]any, 0, len(tiers))
	seenResolutions := make(map[string]bool, len(tiers))
	seenDurations := make(map[int]bool, len(tiers))
	var flags tierConstraintFlags
	for _, tier := range tiers {
		resolution := NormalizeTierResolution(tier.Resolution)
		if resolution == "*" {
			flags.resolutionWildcard = true
		} else if !seenResolutions[resolution] {
			seenResolutions[resolution] = true
			resolutions = append(resolutions, resolution)
		}
		if tier.VideoSeconds == 0 {
			flags.durationWildcard = true
		} else if !seenDurations[tier.VideoSeconds] {
			seenDurations[tier.VideoSeconds] = true
			durations = append(durations, tier.VideoSeconds)
		}
	}
	return resolutions, durations, flags
}

func applyResolutionConstraint(spec *CapabilitySpec, protocolID model.ChannelInterfaceType, resolutions []any, wildcard bool) {
	if wildcard || len(resolutions) == 0 {
		return
	}
	if string(protocolID) == "autodl-comfyui" {
		resolutions = declaredResolutionValues(spec, resolutions)
	}
	if len(resolutions) > 0 {
		spec.Options["vquality"] = OptionConstraint{Values: resolutions}
	}
}

func declaredResolutionValues(spec *CapabilitySpec, resolutions []any) []any {
	declared, ok := spec.Options["vquality"]
	if !ok {
		return resolutions
	}
	allowed := make([]any, 0, len(resolutions))
	for _, resolution := range resolutions {
		if generation.MatchOptionConstraint("vquality", declared, resolution) {
			allowed = append(allowed, resolution)
		}
	}
	return allowed
}

func applyDurationConstraint(spec *CapabilitySpec, durations []any, wildcard bool) {
	if !wildcard && len(durations) > 0 {
		spec.Options["videoSeconds"] = OptionConstraint{Values: durations}
	}
}

func ChannelModelDefaultOptions(channelModel model.ChannelModel, spec CapabilitySpec, normalize NormalizeConfigFunc) (map[string]any, error) {
	config, err := generation.DecodeModelCapabilityConfig(channelModel.CapabilityConfigJSON)
	if err != nil {
		return nil, kernel.BadAuthRequest("渠道模型能力配置无效，请先修复渠道模型")
	}
	if config != nil && normalize != nil {
		config, err = normalize(generation.NormalizeCapability(channelModel.Capability), string(channelModel.Protocol),
			firstNonEmpty(channelModel.ProviderModelKey, channelModel.ModelKey), config)
		if err != nil {
			return nil, err
		}
	}
	if spec.Capability == "image" && spec.ImageParameters != nil {
		return NormalizeLogicalDefaults(spec, generation.ImageParameterDefaults(spec.ImageParameters))
	}
	defaults := defaultsFromCapabilityConfig(channelModel, config)
	if generation.NormalizeCapability(channelModel.Capability) == "video" && PriceTierForIntent(channelModel, Intent{Capability: "video", Options: defaults}) == nil {
		applyFirstPricedTier(defaults, channelModel.PriceTiers)
	}
	return NormalizeLogicalDefaults(spec, defaults)
}

func defaultsFromCapabilityConfig(channelModel model.ChannelModel, config *generation.ModelCapabilityConfig) map[string]any {
	defaults := make(map[string]any)
	if config == nil {
		return defaults
	}
	switch generation.NormalizeCapability(channelModel.Capability) {
	case "image":
		applyImageConfigDefaults(defaults, config.Image)
	case "video":
		applyVideoConfigDefaults(defaults, config.Video)
	}
	return defaults
}

func applyImageConfigDefaults(defaults map[string]any, image *generation.ImageCapabilityConfig) {
	if image == nil {
		return
	}
	defaults["size"] = image.Size.Default
	if image.Quality.Supported {
		defaults["quality"] = image.Quality.Default
	}
	if image.TransparentBackground.Supported {
		defaults["transparentBackground"] = image.TransparentBackground.Default
	}
}

func applyVideoConfigDefaults(defaults map[string]any, video *generation.VideoCapabilityConfig) {
	if video == nil {
		return
	}
	defaults["videoSeconds"] = video.Duration.Default
	defaults["vquality"] = NormalizeTierResolution(video.DefaultResolution)
	if len(video.Ratios) > 0 {
		defaults["size"] = video.DefaultRatio
	}
	if video.GenerateAudio.Supported {
		defaults["videoGenerateAudio"] = video.GenerateAudio.Default
	}
	if video.Watermark.Supported {
		defaults["videoWatermark"] = video.Watermark.Default
	}
}

func applyFirstPricedTier(defaults map[string]any, tiers []model.ChannelModelPriceTier) {
	for _, tier := range tiers {
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		if tier.Resolution != "*" {
			defaults["vquality"] = NormalizeTierResolution(tier.Resolution)
		}
		if tier.VideoSeconds > 0 {
			defaults["videoSeconds"] = tier.VideoSeconds
		}
		return
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}
