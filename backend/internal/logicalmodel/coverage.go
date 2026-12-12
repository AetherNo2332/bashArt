package logicalmodel

import (
	"fmt"
	"math"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
)

// ValidateProductSpecWithinRoutes verifies that every public operation, input
// and option is supported by at least one route capability.
func ValidateProductSpecWithinRoutes(product CapabilitySpec, routeSpecs []CapabilitySpec) error {
	if err := validateRouteCapabilities(product, routeSpecs); err != nil {
		return err
	}
	if err := validateProductOperations(product, routeSpecs); err != nil {
		return err
	}
	for name, constraint := range product.Inputs {
		if !InputConstraintCovered(constraint, name, routeSpecs) {
			return kernel.BadAuthRequest("创作端输入范围超出供应线路能力：" + name)
		}
	}
	for name, constraint := range product.Options {
		if !OptionConstraintCovered(constraint, name, routeSpecs) {
			return kernel.BadAuthRequest("创作端参数超出供应线路能力：" + name)
		}
	}
	return nil
}

func validateRouteCapabilities(product CapabilitySpec, routeSpecs []CapabilitySpec) error {
	capability := generation.NormalizeCapability(product.Capability)
	for _, routeSpec := range routeSpecs {
		if generation.NormalizeCapability(routeSpec.Capability) != capability {
			return kernel.BadAuthRequest("供应线路能力类型与前台模型不一致")
		}
	}
	return nil
}

func validateProductOperations(product CapabilitySpec, routeSpecs []CapabilitySpec) error {
	if len(product.Operations) == 0 {
		if !hasUnrestrictedRoute(routeSpecs) {
			return kernel.BadAuthRequest("创作端生成方式必须从供应线路支持的选项中选择")
		}
		return nil
	}
	for _, operation := range product.Operations {
		if !operationSupported(operation, routeSpecs) {
			return kernel.BadAuthRequest("创作端生成方式不受任何供应线路支持：" + operation)
		}
	}
	return nil
}

func hasUnrestrictedRoute(routeSpecs []CapabilitySpec) bool {
	for _, routeSpec := range routeSpecs {
		if len(routeSpec.Operations) == 0 {
			return true
		}
	}
	return false
}

func operationSupported(operation string, routeSpecs []CapabilitySpec) bool {
	for _, routeSpec := range routeSpecs {
		if len(routeSpec.Operations) == 0 || generation.ContainsNormalized(routeSpec.Operations, operation) {
			return true
		}
	}
	return false
}

func InputConstraintCovered(candidate InputConstraint, name string, routeSpecs []CapabilitySpec) bool {
	for next := candidate.Min; next <= candidate.Max; {
		coveredUntil := next - 1
		for _, routeSpec := range routeSpecs {
			constraint, exists := routeSpec.Inputs[name]
			if !exists {
				constraint = InputConstraint{}
			}
			if constraint.Min <= next && constraint.Max >= next && constraint.Max > coveredUntil {
				coveredUntil = constraint.Max
			}
		}
		if coveredUntil < next {
			return false
		}
		next = coveredUntil + 1
	}
	return true
}

// OptionConstraintCovered is split into value/range helpers so the public
// decision remains readable and each branch stays below the architecture limit.
func OptionConstraintCovered(candidate OptionConstraint, name string, routeSpecs []CapabilitySpec) bool {
	constraints := routeOptionConstraints(name, routeSpecs)
	if len(constraints) == 0 {
		return false
	}
	if anyWildcardConstraint(constraints) {
		return true
	}
	if len(candidate.Values) > 0 {
		return optionValuesCovered(candidate.Values, name, constraints)
	}
	return optionRangeCovered(candidate, name, constraints)
}

func routeOptionConstraints(name string, routeSpecs []CapabilitySpec) []OptionConstraint {
	result := make([]OptionConstraint, 0, len(routeSpecs))
	for _, routeSpec := range routeSpecs {
		if constraint, exists := routeSpec.Options[name]; exists {
			result = append(result, constraint)
		}
	}
	return result
}

func anyWildcardConstraint(constraints []OptionConstraint) bool {
	for _, constraint := range constraints {
		if IsWildcardOptionConstraint(constraint) {
			return true
		}
	}
	return false
}

func optionValuesCovered(values []any, name string, constraints []OptionConstraint) bool {
	for _, value := range values {
		if !OptionValueSupported(name, value, constraints) {
			return false
		}
	}
	return true
}

func optionRangeCovered(candidate OptionConstraint, name string, constraints []OptionConstraint) bool {
	if candidate.Min == nil || candidate.Max == nil {
		return false
	}
	if math.Abs(*candidate.Max-*candidate.Min) < 1e-9 {
		return OptionValueSupported(name, *candidate.Min, constraints)
	}
	if candidate.Step == nil {
		return ContinuousOptionRangeCovered(*candidate.Min, *candidate.Max, constraints)
	}
	return discreteOptionRangeCovered(candidate, name, constraints)
}

func discreteOptionRangeCovered(candidate OptionConstraint, name string, constraints []OptionConstraint) bool {
	step := *candidate.Step
	count := int(math.Floor((*candidate.Max-*candidate.Min)/step+1e-9)) + 1
	if count <= 10000 {
		for index := 0; index < count; index++ {
			value := *candidate.Min + float64(index)*step
			if !OptionValueSupported(name, value, constraints) {
				return false
			}
		}
		return true
	}
	return largeDiscreteRangeCovered(candidate, constraints)
}

func largeDiscreteRangeCovered(candidate OptionConstraint, constraints []OptionConstraint) bool {
	for _, routeConstraint := range constraints {
		if !constraintCoversRange(routeConstraint, candidate) {
			continue
		}
		if routeConstraint.Step == nil || compatibleRangeStep(candidate, routeConstraint) {
			return true
		}
	}
	return false
}

func constraintCoversRange(routeConstraint OptionConstraint, candidate OptionConstraint) bool {
	return routeConstraint.Min != nil &&
		routeConstraint.Max != nil &&
		*routeConstraint.Min <= *candidate.Min &&
		*routeConstraint.Max >= *candidate.Max
}

func compatibleRangeStep(candidate OptionConstraint, routeConstraint OptionConstraint) bool {
	startSteps := (*candidate.Min - *routeConstraint.Min) / *routeConstraint.Step
	stepRatio := *candidate.Step / *routeConstraint.Step
	return nearlyInteger(startSteps) && nearlyInteger(stepRatio)
}

func nearlyInteger(value float64) bool {
	return math.Abs(value-math.Round(value)) < 1e-9
}

func OptionValueSupported(name string, value any, constraints []OptionConstraint) bool {
	for _, constraint := range constraints {
		if IsWildcardOptionConstraint(constraint) || generation.MatchOptionConstraint(name, constraint, value) {
			return true
		}
	}
	return false
}

func IsWildcardOptionConstraint(constraint OptionConstraint) bool {
	for _, value := range constraint.Values {
		if generation.NormalizedScalar(value) == "*" {
			return true
		}
	}
	return false
}

func ContinuousOptionRangeCovered(minimum float64, maximum float64, constraints []OptionConstraint) bool {
	for next := minimum; next <= maximum+1e-9; {
		coveredUntil := next
		advanced := false
		for _, constraint := range constraints {
			if continuousConstraintAdvances(constraint, next, coveredUntil) {
				coveredUntil = *constraint.Max
				advanced = true
			}
		}
		if coveredUntil >= maximum-1e-9 {
			return true
		}
		if !advanced {
			return false
		}
		next = coveredUntil
	}
	return true
}

func continuousConstraintAdvances(constraint OptionConstraint, next float64, coveredUntil float64) bool {
	return constraint.Min != nil &&
		constraint.Max != nil &&
		constraint.Step == nil &&
		*constraint.Min <= next+1e-9 &&
		*constraint.Max >= next-1e-9 &&
		*constraint.Max > coveredUntil
}

func AnyValues(values []string) OptionConstraint {
	result := make([]any, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	return OptionConstraint{Values: result}
}

func BoolValues(supportsTrue bool) OptionConstraint {
	values := []any{false}
	if supportsTrue {
		values = append(values, true)
	}
	return OptionConstraint{Values: values}
}

func NumericRange(minimum float64, maximum float64, step float64) OptionConstraint {
	return OptionConstraint{Min: &minimum, Max: &maximum, Step: &step}
}

func MatchCapability(spec CapabilitySpec, intent Intent) CapabilityMatch {
	reasons := make([]string, 0)
	issues := make([]CapabilityIssue, 0)
	addIssue := func(kind, name, reason string) {
		reasons = append(reasons, reason)
		issues = append(issues, CapabilityIssue{Kind: kind, Name: name, Reason: reason})
	}
	checkImageParameters(spec, intent, addIssue)
	checkCapabilityType(spec, intent, addIssue)
	checkOperation(spec, intent, addIssue)
	checkInputs(spec, intent, addIssue)
	checkOptions(spec, intent, addIssue)
	return CapabilityMatch{Matched: len(reasons) == 0, Reasons: reasons, Issues: issues}
}

type capabilityIssueAdder func(kind, name, reason string)

func checkImageParameters(spec CapabilitySpec, intent Intent, addIssue capabilityIssueAdder) {
	if spec.Capability != "image" || spec.ImageParameters == nil {
		return
	}
	values := make(map[string]any, len(intent.Options))
	for name, value := range intent.Options {
		values[name] = value
	}
	parameters := append([]protocol.ImageParameter(nil), spec.ImageParameters...)
	for index := range parameters {
		parameters[index].Required = false
	}
	if value, exists := values["size"]; exists && generation.CapabilityImageSizePresetMatches(spec, value, values) {
		delete(values, "size")
		parameters = withoutImageParameter(parameters, "size")
	}
	if _, violation := resolveImageParameterValuesDetailed(parameters, values); violation != nil {
		addIssue("image_parameter", violation.Field, violation.Message)
	}
}

func withoutImageParameter(parameters []protocol.ImageParameter, name string) []protocol.ImageParameter {
	result := make([]protocol.ImageParameter, 0, len(parameters))
	for _, parameter := range parameters {
		if parameter.Name != name {
			parameter.Required = false
			result = append(result, parameter)
		}
	}
	return result
}

func checkCapabilityType(spec CapabilitySpec, intent Intent, addIssue capabilityIssueAdder) {
	if generation.NormalizeCapability(intent.Capability) != generation.NormalizeCapability(spec.Capability) {
		addIssue("capability", "capability", "能力类型不匹配")
	}
}

func checkOperation(spec CapabilitySpec, intent Intent, addIssue capabilityIssueAdder) {
	operation := generation.NormalizeCapabilityValue(intent.Operation)
	if operation != "" && len(spec.Operations) > 0 && !generation.ContainsNormalized(spec.Operations, operation) {
		addIssue("operation", "operation", "不支持操作 "+intent.Operation)
	}
}

func checkInputs(spec CapabilitySpec, intent Intent, addIssue capabilityIssueAdder) {
	for inputType, count := range intent.Inputs {
		validateInputCount(spec, inputType, count, addIssue)
	}
	for inputType, constraint := range spec.Inputs {
		if intent.Inputs[inputType] < constraint.Min {
			addIssue("input", inputType, fmt.Sprintf("至少需要 %d 个%s", constraint.Min, capabilityInputLabel(inputType)))
		}
	}
}

func validateInputCount(spec CapabilitySpec, inputType string, count int, addIssue capabilityIssueAdder) {
	if count < 0 {
		addIssue("input", inputType, "输入数量不能小于 0")
		return
	}
	constraint, declared := spec.Inputs[inputType]
	if !declared {
		if count > 0 {
			addIssue("input", inputType, "不支持 "+capabilityInputLabel(inputType)+"输入")
		}
		return
	}
	if count < constraint.Min || count > constraint.Max {
		addIssue("input", inputType, fmt.Sprintf("%s数量需在 %d-%d 之间", capabilityInputLabel(inputType), constraint.Min, constraint.Max))
	}
}

func checkOptions(spec CapabilitySpec, intent Intent, addIssue capabilityIssueAdder) {
	for name, value := range intent.Options {
		canonical := generation.CanonicalModelOptionName(spec.Capability, name)
		if generation.InactiveCapabilityOptionValue(canonical, value) {
			continue
		}
		constraint, declared := spec.Options[canonical]
		if !declared {
			addIssue("option", canonical, "不支持参数 "+capabilityOptionLabel(name))
			continue
		}
		if !generation.MatchOptionConstraint(name, constraint, value) {
			addIssue("option", canonical, "参数 "+capabilityOptionLabel(name)+"超出支持范围")
		}
	}
}

func capabilityOptionLabel(name string) string {
	switch generation.CanonicalCapabilityOptionName(name) {
	case "size":
		return "画面尺寸"
	case "quality":
		return "生成质量"
	case "imageResolution":
		return "图片分辨率"
	case "transparentBackground":
		return "透明背景"
	case "count":
		return "输出数量"
	case "videoSeconds":
		return "视频时长"
	case "vquality":
		return "输出分辨率"
	case "videoGenerateAudio":
		return "同步音频"
	case "videoWatermark":
		return "水印设置"
	case "audioVoice":
		return "音色"
	case "audioFormat":
		return "音频格式"
	case "audioSpeed":
		return "语速"
	case "audioInstructions":
		return "朗读指令"
	default:
		return name
	}
}

func capabilityInputLabel(name string) string {
	switch generation.NormalizeCapabilityValue(name) {
	case "image":
		return "参考图片"
	case "video":
		return "参考视频"
	case "audio":
		return "参考音频"
	case "mask":
		return "蒙版"
	default:
		return name
	}
}
