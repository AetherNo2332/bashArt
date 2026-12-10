package generation

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
)

func DecodeCapabilitySpec(raw string) (CapabilitySpec, error) {
	var spec CapabilitySpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return spec, kernel.BadAuthRequest("能力配置不是有效 JSON")
	}
	normalized, err := NormalizeCapabilitySpec(spec)
	if err != nil {
		return spec, err
	}
	return normalized, nil
}

func ValidateCapabilitySpec(spec CapabilitySpec) error {
	_, err := NormalizeCapabilitySpec(spec)
	return err
}

func NormalizeCapabilitySpec(spec CapabilitySpec) (CapabilitySpec, error) {
	spec.Capability = NormalizeCapability(spec.Capability)
	if spec.Version != 1 {
		return spec, kernel.BadAuthRequest("能力配置 version 必须为 1")
	}
	if spec.Capability == "" {
		return spec, kernel.BadAuthRequest("能力配置必须声明 capability")
	}
	spec.Operations = normalizeSpecOperations(spec.Operations)
	inputs, err := normalizeSpecInputs(spec.Inputs)
	if err != nil {
		return spec, err
	}
	spec.Inputs = inputs
	options, err := normalizeSpecOptions(spec.Capability, spec.Options)
	if err != nil {
		return spec, err
	}
	spec.Options = options
	if spec.Capability == "image" && spec.ImageParameters != nil {
		if err := protocol.ValidateImageParameters(spec.ImageParameters); err != nil {
			return spec, kernel.BadAuthRequest(err.Error())
		}
	}
	return spec, nil
}

func normalizeSpecOperations(values []string) []string {
	operations := make([]string, 0, len(values))
	seenOperations := make(map[string]bool, len(values))
	for _, operation := range values {
		normalized := NormalizeCapabilityValue(operation)
		if normalized != "" && !seenOperations[normalized] {
			seenOperations[normalized] = true
			operations = append(operations, normalized)
		}
	}
	return operations
}
func normalizeSpecInputs(values map[string]InputConstraint) (map[string]InputConstraint, error) {
	normalizedInputs := make(map[string]InputConstraint, len(values))
	for rawName, constraint := range values {
		name := NormalizeCapabilityValue(rawName)
		if name == "" || constraint.Min < 0 || constraint.Max < constraint.Min {
			return nil, kernel.BadAuthRequest("输入能力范围无效")
		}
		if _, exists := normalizedInputs[name]; exists {
			return nil, kernel.BadAuthRequest("输入能力存在重复名称：" + name)
		}
		normalizedInputs[name] = constraint
	}
	return normalizedInputs, nil
}
func normalizeSpecOptions(capability string, values map[string]OptionConstraint) (map[string]OptionConstraint, error) {
	normalizedOptions := make(map[string]OptionConstraint, len(values))
	for rawName, constraint := range values {
		name := CanonicalModelOptionName(capability, rawName)
		if strings.TrimSpace(name) == "" {
			return nil, kernel.BadAuthRequest("能力参数名称不能为空")
		}
		if _, exists := normalizedOptions[name]; exists {
			return nil, kernel.BadAuthRequest("能力参数存在重复别名：" + name)
		}
		if err := validateSpecOptionConstraint(constraint); err != nil {
			return nil, err
		}
		normalizedOptions[name] = constraint
	}
	return normalizedOptions, nil
}
func validateSpecOptionConstraint(constraint OptionConstraint) error {
	hasValues := len(constraint.Values) > 0
	hasRange := constraint.Min != nil || constraint.Max != nil || constraint.Step != nil
	if !hasValues && !hasRange {
		return kernel.BadAuthRequest("能力参数必须声明 values 或数值范围")
	}
	if hasValues && hasRange {
		return kernel.BadAuthRequest("能力参数不能同时声明 values 和数值范围")
	}
	if hasRange && (constraint.Min == nil || constraint.Max == nil) {
		return kernel.BadAuthRequest("数值范围必须同时声明 min 和 max")
	}
	if constraint.Min != nil && constraint.Max != nil && *constraint.Max < *constraint.Min {
		return kernel.BadAuthRequest("能力参数数值范围无效")
	}
	if constraint.Step != nil && *constraint.Step <= 0 {
		return kernel.BadAuthRequest("能力参数 step 必须大于 0")
	}
	return nil
}
