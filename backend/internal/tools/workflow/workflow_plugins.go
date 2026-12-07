// RunningHub 工作流登记与前置校验。
//
// 本文件只拥有三条规则：哪个接口属于哪个工作流插件、插件状态如何投影到对外
// 状态、插件未就绪时如何拒绝。插件运行时的安装、授权与用户状态由调用方解析
// 后以参数注入，避免规则包反向依赖组合根。

package workflow

import (
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
)

const (
	WorkflowPluginRunningHub = "runninghub-workflow-provider"
)

// BundledWorkflowPluginManifests keeps workflow capabilities in the same
// runtime registry as protocol plugins. Execution stays in the workflow
// provider adapter; lifecycle and availability are governed by the plugin
// runtime rather than by individual UI consumers.
func BundledWorkflowPluginManifests() []protocol.Manifest {
	return []protocol.Manifest{
		WorkflowPluginManifest(WorkflowPluginRunningHub, "RunningHub 工作流", "在画布中拉取并执行 RunningHub Workflow 与 App。"),
	}
}

func WorkflowPluginManifest(id, name, description string) protocol.Manifest {
	capabilities := []protocol.Capability{protocol.CapabilityImage, protocol.CapabilityVideo, protocol.CapabilityAudio}
	workflows := make([]protocol.ManifestWorkflow, 0, len(capabilities))
	for _, capability := range capabilities {
		workflows = append(workflows, protocol.ManifestWorkflow{
			ID:         id + "-" + string(capability),
			Label:      name + " · " + string(capability),
			ProviderID: id,
			Capability: capability,
			Parameters: []protocol.Parameter{},
		})
	}
	return protocol.Manifest{
		APIVersion: "yingce.plugin/v1",
		Metadata: protocol.Metadata{
			ID:            id,
			Version:       "1.0.0",
			Name:          name,
			Vendor:        "内置工作流",
			Description:   description,
			Documentation: "# " + name + "\n\n## 宿主运行时合同\n\n该工作流能力由插件运行时统一管理。",
			Enabled:       false,
			Installable:   true,
		},
		Surfaces:    []string{"node", "settings"},
		Runtime:     protocol.ManifestRuntime{Backend: "trusted-backend", Web: "trusted-backend"},
		Permissions: []string{"generation.run", "external.open"},
		Contributes: protocol.ManifestContributions{Workflows: workflows},
	}
}

// WorkflowPluginIDForInterface 把生成接口类型映射到所属工作流插件。
func WorkflowPluginIDForInterface(value string) (string, bool) {
	switch NormalizeWorkflowInterfaceType(value) {
	case "runninghub-workflow-image", "runninghub-workflow-video", "runninghub-workflow-audio":
		return WorkflowPluginRunningHub, true
	default:
		return "", false
	}
}

func NormalizeWorkflowInterfaceType(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// IsRunningHubInterface 判断接口类型是否由 RunningHub 工作流插件承载。
func IsRunningHubInterface(value string) bool {
	pluginID, ok := WorkflowPluginIDForInterface(value)
	return ok && pluginID == WorkflowPluginRunningHub
}

func WorkflowPluginStatus(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}

// WorkflowPluginStatuses 把注入的平台可用性投影成对外状态表。
func WorkflowPluginStatuses(available func(pluginID string) bool) map[string]string {
	statuses := make(map[string]string, 1)
	for _, pluginID := range []string{WorkflowPluginRunningHub} {
		statuses[pluginID] = WorkflowPluginStatus(available != nil && available(pluginID))
	}
	return statuses
}

// WorkflowPluginStatusesFrom 按插件逐个解析可用性；解析失败向上抛出。
func WorkflowPluginStatusesFrom(resolve func(pluginID string) (bool, error)) (map[string]string, error) {
	statuses := make(map[string]string, 1)
	for _, pluginID := range bundledWorkflowPluginIDs() {
		enabled, err := resolve(pluginID)
		if err != nil {
			return nil, err
		}
		statuses[pluginID] = WorkflowPluginStatus(enabled)
	}
	return statuses, nil
}

func bundledWorkflowPluginIDs() []string {
	return []string{WorkflowPluginRunningHub}
}

// ResolveWorkflowPlugin 解析接口所属插件；未知接口直接拒绝。
func ResolveWorkflowPlugin(interfaceType string) (string, error) {
	pluginID, ok := WorkflowPluginIDForInterface(interfaceType)
	if !ok {
		return "", WorkflowPluginUnknownError()
	}
	return pluginID, nil
}

// RequireWorkflowPluginEnabled 是提交前的插件前置校验：只有明确“已启用”才放行。
func RequireWorkflowPluginEnabled(pluginID string, enabled bool) error {
	if enabled {
		return nil
	}
	return WorkflowPluginDisabledError(pluginID)
}

func WorkflowPluginUnknownError() error {
	return kernel.Forbidden("未知工作流插件")
}

func WorkflowPluginDisabledError(pluginID string) error {
	if pluginID == WorkflowPluginRunningHub {
		return kernel.Forbidden("RunningHub 工作流插件未启用")
	}
	return kernel.Forbidden("工作流插件未启用")
}
