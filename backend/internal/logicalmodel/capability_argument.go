package logicalmodel

import "yingce/backend/internal/kernel"

func CapabilityMismatchError(match CapabilityMatch) error {
	details := map[string]any{"capabilityIssues": match.Issues}
	for _, issue := range match.Issues {
		if issue.Kind != "option" && issue.Kind != "image_parameter" {
			continue
		}
		field := issue.Name
		if field == "vquality" {
			field = "quality"
		}
		details["field"] = field
		details["issue"] = "unsupported_value"
		details["message"] = issue.Reason
		break
	}
	return kernel.NewModelError(kernel.ErrCodeModelCapabilityNotSupported, "所选模型不支持当前请求").WithDetails(details)
}

func CapabilityInputLabel(name string) string  { return capabilityInputLabel(name) }
func CapabilityOptionLabel(name string) string { return capabilityOptionLabel(name) }
