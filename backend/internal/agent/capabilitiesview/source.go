package capabilitiesview

import (
	"encoding/json"

	"yingce/backend/internal/agent/capability"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/agentprofiles"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/skills/defaults"
)

// DefinitionSource binds one composition-root definition family to the wire
// projection. Callbacks carry definition values only; no runtime Host or
// persistence handle enters this package.
type DefinitionSource[D any] struct {
	NormalizeScope   func(string, agentruntime.BusinessScope) (agentruntime.BusinessScope, error)
	PublicScope      func(agentruntime.BusinessScope) agentruntime.BusinessScope
	BusinessScope    func(agentruntime.CloudAgentRequest) agentruntime.BusinessScope
	Resolve          func(string, string) (D, error)
	Project          func(D) agentprofiles.Definition
	Authorize        func(D, string, agentruntime.CloudAgentRequest) (*model.CanvasProject, error)
	Compile          func(D, agentruntime.CloudAgentRequest, bool) (capability.Snapshot, []json.RawMessage, error)
	DefaultSkills    func(string, string, string) (*defaults.AgentSkillDefaultsSummary, error)
	Availability     func() (agentscheduler.AgentAvailability, error)
	WebSearchEnabled func() (bool, error)
	CapabilitySet    func() CapabilitySet
}

// NewService validates the source and builds the projection service. Scope
// resolution, definition lookup and directory compilation keep their exact
// order: normalize, resolve, authorize, then compile.
func NewService[D any](source DefinitionSource[D]) (*Service, error) {
	if source.NormalizeScope == nil || source.BusinessScope == nil || source.Resolve == nil || source.Project == nil ||
		source.Authorize == nil || source.Compile == nil || source.DefaultSkills == nil ||
		source.Availability == nil || source.WebSearchEnabled == nil || source.CapabilitySet == nil {
		return nil, kernel.Forbidden("Agent capabilities unavailable")
	}
	return &Service{
		NormalizeScope: source.NormalizeScope,
		PublicScope:    source.PublicScope,
		ResolveDefinition: func(business, id string) (agentprofiles.Definition, error) {
			definition, err := source.Resolve(business, id)
			if err != nil {
				return agentprofiles.Definition{}, err
			}
			return source.Project(definition), nil
		},
		AuthorizeDefinition: func(id, userID string, req agentruntime.CloudAgentRequest) error {
			definition, err := source.Resolve(source.BusinessScope(req).Type, id)
			if err != nil {
				return err
			}
			_, err = source.Authorize(definition, userID, req)
			return err
		},
		CompileDirectory: func(id string, req agentruntime.CloudAgentRequest, skills bool) (capability.Snapshot, []json.RawMessage, error) {
			definition, err := source.Resolve(source.BusinessScope(req).Type, id)
			if err != nil {
				return capability.Snapshot{}, nil, err
			}
			return source.Compile(definition, req, skills)
		},
		DefaultSkills:    source.DefaultSkills,
		Availability:     source.Availability,
		WebSearchEnabled: source.WebSearchEnabled,
		CapabilitySet:    source.CapabilitySet,
	}, nil
}
