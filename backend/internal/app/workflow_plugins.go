// 工作流插件：app 侧只保留运行时状态读取与用户授权接线；插件登记、状态投影
// 和“未就绪即拒绝”的规则在 internal/tools/workflow。

package app

import (
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	workflowtools "yingce/backend/internal/tools/workflow"
)

const (
	WorkflowPluginRunningHub = workflowtools.WorkflowPluginRunningHub
)

// bundledWorkflowPluginManifests keeps workflow capabilities in the same
// runtime registry as protocol plugins. The execution implementation remains
// in the workflow provider adapter for now, but lifecycle and availability are
// governed by the plugin runtime rather than by individual UI consumers.
func bundledWorkflowPluginManifests() []protocol.Manifest {
	return workflowtools.BundledWorkflowPluginManifests()
}

func (s *Service) WorkflowPluginStatuses() map[string]string {
	return workflowtools.WorkflowPluginStatuses(func(pluginID string) bool {
		state, err := s.pluginStateForUser(nil, pluginID, s.Plugins())
		return err == nil && state.PlatformAvailable
	})
}

func (s *Service) WorkflowPluginStatusesForUser(userID string) (map[string]string, error) {
	actor := &model.User{ID: strings.TrimSpace(userID)}
	return workflowtools.WorkflowPluginStatusesFrom(func(pluginID string) (bool, error) {
		state, err := s.pluginStateForUser(actor, pluginID, s.Plugins())
		if err != nil {
			return false, err
		}
		return state.EffectiveEnabled, nil
	})
}

func (s *Service) RequireWorkflowPluginForInterface(interfaceType string) error {
	pluginID, err := workflowtools.ResolveWorkflowPlugin(workflowtools.NormalizeWorkflowInterfaceType(interfaceType))
	if err != nil {
		return err
	}
	status, exists := s.WorkflowPluginStatuses()[pluginID]
	return workflowtools.RequireWorkflowPluginEnabled(pluginID, exists && status == "enabled")
}

func (s *Service) RequireWorkflowPluginForUser(userID string, interfaceType string) error {
	pluginID, err := workflowtools.ResolveWorkflowPlugin(workflowtools.NormalizeWorkflowInterfaceType(interfaceType))
	if err != nil {
		return err
	}
	if err := s.RequirePluginForUser(userID, pluginID); err != nil {
		return workflowtools.WorkflowPluginDisabledError(pluginID)
	}
	return nil
}
