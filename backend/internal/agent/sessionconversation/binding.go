package sessionconversation

import (
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type BindingDefinition struct {
	ID       string
	ReadOnly bool
}
type BindingPorts struct {
	Normalize  func(string, runtime.AgentConversationSelector) (runtime.AgentConversationSelector, error)
	Definition func(string, string) (BindingDefinition, error)
	Authorize  func(string, runtime.CloudAgentRequest) error
}

func ResolveBinding(ports BindingPorts, userID string, selector runtime.AgentConversationSelector) (model.AgentConversationBinding, error) {
	var binding model.AgentConversationBinding
	if userID == "" {
		return binding, kernel.Unauthorized("请先登录")
	}
	if ports.Normalize == nil || ports.Definition == nil || ports.Authorize == nil {
		return binding, ErrUnavailable
	}
	selector, err := ports.Normalize(userID, selector)
	if err != nil {
		return binding, err
	}
	scope := selector.Scope
	if runtime.ValidateIdentifier(scope.Type, "业务类型", 40) != nil || runtime.ValidateIdentifier(scope.ID, "业务对象 ID", 80) != nil {
		return binding, kernel.BadAuthRequest("需要有效的业务类型和对象 ID")
	}
	definition, err := ports.Definition(scope.Type, selector.AgentDefinitionID)
	if err != nil {
		return binding, err
	}
	req := runtime.CloudAgentRequest{Scope: &scope, PermissionMode: "request_approval", ReadOnlyProfile: definition.ReadOnly}
	if scope.Type == "canvas" {
		req.CanvasID = scope.ID
	}
	if err := ports.Authorize(userID, req); err != nil {
		return binding, err
	}
	return model.AgentConversationBinding{ScopeType: scope.Type, ScopeID: scope.ID, AgentDefinitionID: definition.ID}, nil
}
