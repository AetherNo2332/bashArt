// AutoDL 工作流的固定画面规格规范化：插件清单声明可选分辨率标签，
// 服务端只接受清单里的预设值或管理员显式选择的标签，忽略客户端伪造的 fixedScreenSpec。

package generation

import (
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
)

// AutoDLGenericWorkflowID 是插件未声明具体工作流时提供预设值的清单条目；模型 ID 本身原样传递。
const AutoDLGenericWorkflowID = "*"

const (
	maxAutoDLResolutionValues = 32
	maxAutoDLResolutionRunes  = 40
)

// NormalizeAutoDLVideoScreenSpec 用插件清单里的工作流合同规范化 AutoDL 视频能力。
// workflows 由调用方从官方插件包读取；本函数只做纯规则，不访问文件系统。
func NormalizeAutoDLVideoScreenSpec(profile *VideoCapabilityConfig, modelName string, workflows []protocol.ManifestWorkflow) (*VideoCapabilityConfig, error) {
	modelName = strings.TrimPrefix(strings.TrimSpace(modelName), "models/")
	if modelName == "" {
		return nil, kernel.BadAuthRequest("请填写 AutoDL 上游工作流 ID")
	}
	var exact, generic *VideoScreenSpecConfig
	for _, workflow := range workflows {
		if workflow.ProviderID != "autodl-comfyui" || (workflow.ID != modelName && workflow.ID != AutoDLGenericWorkflowID) {
			continue
		}
		spec := videoScreenSpecFromWorkflow(workflow)
		if workflow.ID == modelName {
			exact = &spec
		} else {
			generic = &spec
		}
	}
	fixed := exact
	if fixed == nil {
		fixed = generic
	}
	if fixed == nil || len(fixed.Resolutions) == 0 || !ContainsCapabilityString(fixed.Resolutions, fixed.DefaultResolution) {
		return nil, kernel.BadAuthRequest("AutoDL 插件未声明有效的默认分辨率预设，请更新插件")
	}
	value := *profile
	// AutoDL workflows do not declare an independent aspect-ratio parameter.
	value.Ratios, value.DefaultRatio = []string{}, ""
	value.Resolutions = CleanVideoScreenSpecValues(profile.Resolutions)
	value.DefaultResolution = strings.TrimSpace(profile.DefaultResolution)
	if len(value.Resolutions) > maxAutoDLResolutionValues {
		return nil, kernel.BadAuthRequest("AutoDL 分辨率最多配置 32 个")
	}
	selected, selectedDefault, err := selectVideoScreenSpecValues(value.Resolutions, value.DefaultResolution, fixed.Resolutions)
	if err != nil {
		return nil, err
	}
	value.Resolutions, value.DefaultResolution = selected, selectedDefault
	value.FixedScreenSpec = fixed
	return &value, nil
}

// videoScreenSpecFromWorkflow 读取工作流清单里 resolution 参数的预设与默认值。
func videoScreenSpecFromWorkflow(workflow protocol.ManifestWorkflow) VideoScreenSpecConfig {
	spec := VideoScreenSpecConfig{Ratios: []string{}, Resolutions: []string{}}
	for _, parameter := range workflow.Parameters {
		if parameter.Mapping != "resolution" && parameter.Name != "resolution" {
			continue
		}
		spec.Resolutions = CleanVideoScreenSpecValues(parameter.Values)
		spec.DefaultResolution, _ = workflow.Defaults[parameter.Name].(string)
		spec.DefaultResolution = strings.TrimSpace(spec.DefaultResolution)
	}
	return spec
}

// selectVideoScreenSpecValues 校验标签长度与数量，把预设标签恢复成清单写法，并保证默认值在所选值内。
func selectVideoScreenSpecValues(resolutions []string, defaultResolution string, presets []string) ([]string, string, error) {
	for i, resolution := range resolutions {
		if len([]rune(resolution)) > maxAutoDLResolutionRunes {
			return nil, "", kernel.BadAuthRequest("AutoDL 分辨率标签不能超过 40 个字符：" + resolution)
		}
		// Preset labels keep their original spelling; custom labels are kept as entered.
		for _, preset := range presets {
			if strings.EqualFold(resolution, preset) {
				resolutions[i] = preset
				break
			}
		}
		if strings.EqualFold(resolutions[i], defaultResolution) {
			defaultResolution = resolutions[i]
		}
	}
	if len(resolutions) == 0 || !ContainsCapabilityString(resolutions, defaultResolution) {
		return nil, "", kernel.BadAuthRequest("请至少选择一个完整分辨率，并从所选值中设置默认值")
	}
	return resolutions, defaultResolution, nil
}

// CleanVideoScreenSpecValues 去空白、去重（大小写不敏感），保留原始写法。
func CleanVideoScreenSpecValues(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool)
	for _, value := range values {
		value = strings.TrimSpace(value)
		key := strings.ToLower(value)
		if value != "" && !seen[key] {
			result = append(result, value)
			seen[key] = true
		}
	}
	return result
}
