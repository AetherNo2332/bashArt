package application

import (
	"strings"

	"yingce/backend/internal/model"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

// WorkflowPlugins adapts plugin enablement to the workflow application port.
// The workflow runtime owns dispatch rules; plugin state and user requirements
// stay in this package.
type WorkflowPlugins struct {
	Service *Service
}

var _ workflowapp.PluginPort = WorkflowPlugins{}

func (p WorkflowPlugins) WorkflowPluginState(userID, id string) (workflowapp.PluginState, error) {
	if p.Service == nil {
		return workflowapp.PluginState{}, ErrUnavailable
	}
	var actor *model.User
	if userID = strings.TrimSpace(userID); userID != "" {
		actor = &model.User{ID: userID}
	}
	state, err := p.Service.PluginState(actor, id)
	return workflowapp.PluginState{PlatformAvailable: state.PlatformAvailable, EffectiveEnabled: state.EffectiveEnabled}, err
}

func (p WorkflowPlugins) RequirePluginForUser(userID, id string) error {
	if p.Service == nil {
		return ErrUnavailable
	}
	return p.Service.RequirePluginForUser(userID, id)
}
