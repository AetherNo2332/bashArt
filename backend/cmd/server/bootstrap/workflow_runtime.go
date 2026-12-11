package bootstrap

import (
	"yingce/backend/internal/generation/polling"
	pluginapp "yingce/backend/internal/plugincenter/application"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

// newWorkflowRuntime is the composition-only constructor. Transport, state and
// logging are narrow injected ports; the repository already implements
// workflowapp.StateStore and the plugin application owns enablement rules.
func newWorkflowRuntime(state workflowapp.StateStore, plugins *pluginapp.Service, transport workflowapp.Transport, policy func() polling.Policy, log func(userID, taskID, level, message, detail string) error) (*workflowapp.Runtime, error) {
	if state == nil || plugins == nil || log == nil {
		return nil, workflowapp.ErrUnavailable
	}
	return workflowapp.New(workflowapp.Dependencies{
		Transport:  transport,
		State:      state,
		Plugins:    pluginapp.WorkflowPlugins{Service: plugins},
		PollPolicy: policy,
		Log:        log,
	})
}
