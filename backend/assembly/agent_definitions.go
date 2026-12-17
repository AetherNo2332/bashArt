package assembly

import (
	"context"
	"fmt"
	"sort"
	"strings"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/route"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/toolapi"
)

// DefaultAgentDefinitionID and DefaultAgentDefinitionVersion are the single
// server-owned definition this build can resolve. First send asks the
// resolver for the current binding; every later session/run pins this exact
// version and fails closed when it cannot be resolved unchanged.
const (
	DefaultAgentDefinitionID      = "platform.agent"
	DefaultAgentDefinitionVersion = 1
)

// Policy limits of the server-owned default definition. These are frozen into
// every run snapshot; a model-step billing/preflight adapter must still quote
// and enforce the real model route before calling an upstream (R07).
const (
	defaultAgentSystemPrompt  = "You are the bashArt agent. Use only the tools provided for the active scope."
	defaultAgentMaxSteps      = 12
	defaultAgentMaxCost       = int64(50_000)
	defaultAgentMaxOutput     = 4096
	defaultAgentContextWindow = 131_072
)

// agentScopeEnabled is the closed list of scope types that have a real Agent
// tool/context provider on this platform. Unknown or disabled scopes fail with
// api.ErrScopeNotEnabled instead of resolving a fabricated definition.
func agentScopeEnabled(scopeType string) bool {
	switch scopeType {
	case "asset", "drama", "drama_episode":
		return true
	}
	return false
}

// toolScopeMatches returns whether one frozen tool spec applies to the run's
// effective scope. A tool with no declared scope is a cross-scope read-only
// capability (for example the critique report reader). Drama episode runs also
// include the work-scoped drama readers because the episode lives under a work.
func toolScopeMatches(toolScopes []string, scopeType string) bool {
	if len(toolScopes) == 0 {
		return true
	}
	for _, scope := range toolScopes {
		if scope == scopeType {
			return true
		}
		if scopeType == "drama_episode" && scope == "drama" {
			return true
		}
	}
	return false
}

type platformAgentScopeGate struct{}

func (platformAgentScopeGate) CheckScope(_ context.Context, caller dto.Caller, scope dto.ScopeRef) error {
	if strings.TrimSpace(caller.UserID) == "" {
		return agentapi.ErrDenied
	}
	if !agentScopeEnabled(scope.Type) || strings.TrimSpace(scope.ID) == "" {
		return fmt.Errorf("%w: scope type %q is not enabled", agentapi.ErrScopeNotEnabled, scope.Type)
	}
	return nil
}

func newPlatformAgentScopeGate() agentapi.ScopeGate { return platformAgentScopeGate{} }

// platformAgentAuthorizer backs the single management Authorizer axis with
// identity's live account check and registered "agent" target kind. A caller
// can only act for its own account; read actions require read, all mutations
// require write. No request field can select another owner.
type platformAgentAuthorizer struct {
	identity *identity.Module
}

func newPlatformAgentAuthorizer(subject *identity.Module) *platformAgentAuthorizer {
	return &platformAgentAuthorizer{identity: subject}
}

func (a *platformAgentAuthorizer) Authorize(ctx context.Context, caller dto.Caller, action string, target agentapi.AuthTarget) error {
	if a == nil || a.identity == nil || strings.TrimSpace(caller.UserID) == "" || strings.TrimSpace(action) == "" {
		return agentapi.ErrDenied
	}
	if target.OwnerUserID != "" && target.OwnerUserID != caller.UserID {
		return agentapi.ErrDenied
	}
	var capability identityapi.Capability
	switch action {
	case agentapi.ActionReadSession, agentapi.ActionReadRun:
		capability = "read"
	case agentapi.ActionWriteSession, agentapi.ActionDecide, agentapi.ActionCancel:
		capability = "write"
	default:
		return agentapi.ErrDenied
	}
	principal, err := a.identity.TaskPrincipal(ctx, caller.UserID)
	if err != nil || principal.UserID != caller.UserID || principal.Status != "active" {
		return fmt.Errorf("%w: caller account is not active", agentapi.ErrDenied)
	}
	if err := a.identity.Authorize(ctx, principal, identityapi.AccessRequest{
		Kind: "agent", Capability: capability, Owners: []string{caller.UserID},
	}); err != nil {
		return fmt.Errorf("%w: %v", agentapi.ErrDenied, err)
	}
	return nil
}

type platformAgentModels interface {
	Models(ctx context.Context, includeArchived bool) ([]logicalmodelapi.LogicalModel, error)
}

// platformAgentDefinitionResolver resolves the single frozen definition from
// the same route catalog that assembly registered (never a second catalog),
// selects the first enabled text logical model deterministically, and filters
// tools by their declared effective scope.
type platformAgentDefinitionResolver struct {
	catalog *route.T
	models  platformAgentModels
}

func newPlatformAgentDefinitionResolver(catalog *route.T, models platformAgentModels) *platformAgentDefinitionResolver {
	return &platformAgentDefinitionResolver{catalog: catalog, models: models}
}

func (r *platformAgentDefinitionResolver) Resolve(ctx context.Context, req agentapi.ResolveDefinitionRequest) (agentapi.RunDefinition, error) {
	if r == nil || r.catalog == nil || r.models == nil {
		return agentapi.RunDefinition{}, fmt.Errorf("%w: agent definition resolver is not wired", agentapi.ErrDefinitionNotFound)
	}
	if req.DefinitionID != "" && req.DefinitionID != DefaultAgentDefinitionID {
		return agentapi.RunDefinition{}, fmt.Errorf("%w: unknown definition %q", agentapi.ErrDefinitionNotFound, req.DefinitionID)
	}
	if req.Version != 0 && req.Version != DefaultAgentDefinitionVersion {
		return agentapi.RunDefinition{}, fmt.Errorf("%w: definition %s@v%d is not available", agentapi.ErrDefinitionMismatch, req.DefinitionID, req.Version)
	}
	if !agentScopeEnabled(req.Scope.Type) || strings.TrimSpace(req.Scope.ID) == "" {
		return agentapi.RunDefinition{}, fmt.Errorf("%w: scope type %q is not enabled", agentapi.ErrScopeNotEnabled, req.Scope.Type)
	}
	models, err := r.models.Models(ctx, false)
	if err != nil {
		return agentapi.RunDefinition{}, fmt.Errorf("assembly: resolve agent model: %w", err)
	}
	eligible := make([]logicalmodelapi.LogicalModel, 0, len(models))
	for _, model := range models {
		if model.Enabled && model.Capability == "text" && strings.TrimSpace(model.Code) != "" {
			eligible = append(eligible, model)
		}
	}
	sort.Slice(eligible, func(i, j int) bool {
		if eligible[i].Code != eligible[j].Code {
			return eligible[i].Code < eligible[j].Code
		}
		return eligible[i].ID < eligible[j].ID
	})
	if len(eligible) == 0 {
		return agentapi.RunDefinition{}, fmt.Errorf("%w: no enabled text model for the agent definition", agentapi.ErrDefinitionNotFound)
	}
	tools := make([]toolapi.Spec, 0, len(r.catalog.Catalog()))
	for _, spec := range r.catalog.Catalog() {
		if toolScopeMatches(spec.Scopes, req.Scope.Type) {
			tools = append(tools, spec)
		}
	}
	names := make([]string, 0, len(tools))
	for _, spec := range tools {
		names = append(names, string(spec.Name))
	}
	sort.Strings(names)
	return agentapi.RunDefinition{
		ID: DefaultAgentDefinitionID, Version: DefaultAgentDefinitionVersion,
		SystemPrompt: defaultAgentSystemPrompt, ModelID: eligible[0].Code,
		ToolNames: names, PermissionMode: "default",
		MaxSteps: defaultAgentMaxSteps, MaxTokensPerStep: defaultAgentMaxOutput,
		MaxCostMicrocredits: defaultAgentMaxCost, ModelContextWindow: defaultAgentContextWindow,
		Tools: tools,
	}, nil
}

var (
	_ agentapi.DefinitionResolver = (*platformAgentDefinitionResolver)(nil)
	_ agentapi.ScopeGate          = platformAgentScopeGate{}
	_ agentapi.Authorizer         = (*platformAgentAuthorizer)(nil)
)
