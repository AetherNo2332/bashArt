package registry

import (
	"yingce/backend/internal/agent/capability"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

// AuthorizeDefinition applies account-skill admission before delegating to the
// caller-bound business object authorizer. The payload stays generic so a
// composition runtime (Host) never enters this package's type surface.
func AuthorizeDefinition[A any](allowUserSkills bool, skillIDs []string, authorized bool, payload A, authorize func(A, string, agentruntime.CloudAgentRequest) (*model.CanvasProject, error), userID string, req agentruntime.CloudAgentRequest) (*model.CanvasProject, error) {
	if err := capability.AuthorizeUserSkills(allowUserSkills, skillIDs); err != nil {
		return nil, err
	}
	if !authorized || authorize == nil {
		return nil, ErrUnavailable
	}
	return authorize(payload, userID, req)
}
