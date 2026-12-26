package assembly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"bashart/backend/capability/agentgateway"
	agentgatewayapi "bashart/backend/capability/agentgateway/api"
	"bashart/backend/capability/agentgateway/operations"
	agentgatewayhttp "bashart/backend/capability/agentgateway/surface/http"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/reasoning"
	"bashart/backend/capability/logicalmodel/window"
	skillsapi "bashart/backend/capability/skills/api"
	"bashart/backend/foundation/toolapi"
	route "bashart/backend/foundation/toolcatalog"
	agentcontextapi "bashart/backend/foundation/turncontext"
)

// Default limits and the frozen default Agent definition identity returned by
// the platform profile endpoint. These mirror the server-owned defaults the
// old Go path froze into every run; Node may only shrink the returned set and
// can never raise a platform ceiling through the request.
const (
	agentWorkerDefaultDefinitionID      = "platform.agent"
	agentWorkerDefaultDefinitionVersion = 1

	agentWorkerMaxProfileBodyBytes    = 64 << 10
	agentWorkerMaxInvokeBodyBytes     = 2 << 20
	agentWorkerMaxResultBodyBytes     = 64 << 10
	agentWorkerMaxContextBodyBytes    = 256 << 10
	agentWorkerMaxContextSelections   = 64
	agentWorkerMaxRunIDLength         = 256
	agentWorkerMaxOperationIDLength   = 512
	agentWorkerMaxIdemKeyLength       = 256
	agentWorkerMaxToolNameLength      = 128
	agentWorkerMaxScopeIDLength       = 512
	agentWorkerMaxWorkerIDLength      = 256
	agentWorkerMaxSelectionIDLength   = 256
	agentWorkerMaxSelectionKindLength = 64
	agentWorkerMaxSelectionRefLength  = 1024
)

// AgentWorkerModelCatalog is the read-only logical-model directory needed by
// the profile endpoint. *logicalmodel.Module satisfies it.
type AgentWorkerModelCatalog interface {
	Models(ctx context.Context, includeArchived bool) ([]logicalmodelapi.LogicalModel, error)
	Revision(ctx context.Context, id string) (logicalmodelapi.Revision, error)
}

// AgentWorkerOwnerDirectory is the trusted Identity seam used by the platform
// endpoints: live owner status and the fail-closed target authorization.
// *identity.Module satisfies it.
type AgentWorkerOwnerDirectory interface {
	TaskPrincipal(ctx context.Context, userID string) (identityapi.Principal, error)
	Authorize(ctx context.Context, principal identityapi.Principal, request identityapi.AccessRequest) error
}

// AgentWorkerSkillResolver is the optional read-only skill resolution seam used
// by the platform profile endpoint. *skills.Module satisfies it.
type AgentWorkerSkillResolver interface {
	ResolveSkills(ctx context.Context, principal identityapi.Principal, scope string) (skillsapi.ResolvedSkillsSnapshot, error)
}

// AgentWorkerLimits are the policy ceilings returned in the platform profile.
// Node owns its static default profile; it can only narrow these limits.
type AgentWorkerLimits struct {
	MaxSteps            int   `json:"max_steps"`
	MaxTokensPerStep    int   `json:"max_tokens_per_step"`
	MaxCostMicrocredits int64 `json:"max_cost_microcredits"`
	ContextWindow       int   `json:"context_window"`
	MaxToolCallsPerStep int   `json:"max_tool_calls_per_step,omitempty"`
	MaxQueuePerSession  int   `json:"max_queue_per_session,omitempty"`
	MaxQueuePerUser     int   `json:"max_queue_per_user,omitempty"`
	// MaxReadCallsPerRun bounds the skill.file.read calls one agent run may
	// spend. It is always serialized (default 20, policy range 1..200).
	MaxReadCallsPerRun int `json:"max_read_calls_per_run"`
}

// AgentWorkerPlatformDeps is the closed dependency statement of the v1
// platform endpoints owned by B06: /profile, /tools/invoke, /tools/result and
// /context/fetch. Keys and tokens are passed in by the composition root and
// are never logged or returned.
type AgentWorkerPlatformDeps struct {
	ServiceToken  string
	DelegationKey string
	ApprovalKey   string
	Now           func() time.Time
	// ClockSkew is used as given when verifying delegations; zero disables the
	// skew allowance. AgentWorkerWiringConfigFromEnv supplies
	// agentgateway.DefaultClockSkew when the environment leaves it unset.
	ClockSkew time.Duration

	Catalog          *route.T
	Models           AgentWorkerModelCatalog
	Owners           AgentWorkerOwnerDirectory
	Skills           AgentWorkerSkillResolver
	ContextProviders []agentcontextapi.Provider
	Journal          *operations.T
	VerifyControl    AgentWorkerVerifyControl

	Limits AgentWorkerLimits
	// Policy optionally supplies live agent.policy overrides per /profile call.
	// Zero fields fall back to Limits / built-in defaults.
	Policy            func(context.Context) agentgatewayapi.AgentPolicy
	DefinitionID      string
	DefinitionVersion int
}

// AgentWorkerPlatform serves the Node -> Go platform v1 endpoints. It is a
// per-process value with immutable dependencies; every request re-authenticates
// the service token, the user delegation and the live owner/target state.
type AgentWorkerPlatform struct {
	serviceToken      string
	delegationKey     []byte
	approvalKey       []byte
	now               func() time.Time
	skew              time.Duration
	catalog           *route.T
	models            AgentWorkerModelCatalog
	owners            AgentWorkerOwnerDirectory
	skills            AgentWorkerSkillResolver
	contextProviders  []agentcontextapi.Provider
	journal           *operations.T
	verifyControl     AgentWorkerVerifyControl
	limits            AgentWorkerLimits
	policy            func(context.Context) agentgatewayapi.AgentPolicy
	definitionID      string
	definitionVersion int
}

// NewAgentWorkerPlatform validates the complete dependency statement and
// returns the platform handler. Missing security inputs fail closed at
// construction; optional limits fall back to the server defaults.
func NewAgentWorkerPlatform(deps AgentWorkerPlatformDeps) (*AgentWorkerPlatform, error) {
	if strings.TrimSpace(deps.ServiceToken) == "" {
		return nil, errors.New("assembly: agent worker platform service token is required")
	}
	if deps.DelegationKey == "" {
		return nil, errors.New("assembly: agent worker platform delegation key is required")
	}
	if deps.ApprovalKey == "" {
		return nil, errors.New("assembly: agent worker platform approval key is required")
	}
	if deps.Catalog == nil {
		return nil, errors.New("assembly: agent worker platform tool catalog is required")
	}
	if deps.Models == nil {
		return nil, errors.New("assembly: agent worker platform model catalog is required")
	}
	if deps.Owners == nil {
		return nil, errors.New("assembly: agent worker platform owner directory is required")
	}
	if deps.Journal == nil {
		return nil, errors.New("assembly: agent worker platform operation journal is required")
	}
	if deps.VerifyControl == nil {
		return nil, errors.New("assembly: agent worker platform control verifier is required")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	skew := deps.ClockSkew
	if skew < 0 {
		return nil, errors.New("assembly: agent worker platform clock skew must not be negative")
	}
	limits := deps.Limits
	if limits.MaxSteps <= 0 {
		limits.MaxSteps = agentgatewayapi.DefaultMaxStepsPerTurn
	}
	if limits.MaxTokensPerStep <= 0 {
		limits.MaxTokensPerStep = agentgatewayapi.DefaultMaxTokensPerStep
	}
	if limits.MaxCostMicrocredits <= 0 {
		limits.MaxCostMicrocredits = agentgatewayapi.DefaultMaxCostMicrocredits
	}
	if limits.ContextWindow <= 0 {
		limits.ContextWindow = agentgatewayapi.DefaultContextWindow
	}
	if limits.MaxToolCallsPerStep <= 0 {
		limits.MaxToolCallsPerStep = agentgatewayapi.DefaultMaxToolCallsPerStep
	}
	if limits.MaxQueuePerSession <= 0 {
		limits.MaxQueuePerSession = agentgatewayapi.DefaultMaxQueuePerSession
	}
	if limits.MaxQueuePerUser <= 0 {
		limits.MaxQueuePerUser = agentgatewayapi.DefaultMaxQueuePerUser
	}
	if limits.MaxReadCallsPerRun <= 0 {
		limits.MaxReadCallsPerRun = agentgatewayapi.DefaultMaxReadCallsPerRun
	}
	definitionID := strings.TrimSpace(deps.DefinitionID)
	if definitionID == "" {
		definitionID = agentWorkerDefaultDefinitionID
	}
	definitionVersion := deps.DefinitionVersion
	if definitionVersion <= 0 {
		definitionVersion = agentWorkerDefaultDefinitionVersion
	}
	return &AgentWorkerPlatform{
		serviceToken:  deps.ServiceToken,
		delegationKey: append([]byte(nil), []byte(deps.DelegationKey)...),
		approvalKey:   append([]byte(nil), []byte(deps.ApprovalKey)...),
		now:           now, skew: skew,
		catalog:           deps.Catalog,
		models:            deps.Models,
		owners:            deps.Owners,
		skills:            deps.Skills,
		contextProviders:  append([]agentcontextapi.Provider(nil), deps.ContextProviders...),
		journal:           deps.Journal,
		verifyControl:     deps.VerifyControl,
		limits:            limits,
		policy:            deps.Policy,
		definitionID:      definitionID,
		definitionVersion: definitionVersion,
	}, nil
}

// Register mounts this handler's exact platform v1 routes on the mux. Each
// route is registered individually so another owner can add sibling platform
// endpoints on the same base without a pattern conflict.
func (h *AgentWorkerPlatform) Register(mux *http.ServeMux) {
	if h == nil || mux == nil {
		return
	}
	for _, path := range []string{
		agentgateway.PlatformBasePath + "/profile",
		agentgateway.PlatformBasePath + "/tools/invoke",
		agentgateway.PlatformBasePath + "/tools/result",
		agentgateway.PlatformBasePath + "/context/fetch",
	} {
		mux.Handle(path, h)
	}
}

// ServeHTTP dispatches the four v1 platform endpoints. Every non-2xx response
// uses the frozen platform error envelope; no credential, key or provider prose
// is written to the response.
func (h *AgentWorkerPlatform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "agent worker platform is not wired", false))
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusMethodNotAllowed, "invalid", "method not allowed", false))
		return
	}
	switch r.URL.Path {
	case agentgateway.PlatformBasePath + "/profile":
		h.serveAgentWorkerProfile(w, r)
	case agentgateway.PlatformBasePath + "/tools/invoke":
		h.serveAgentWorkerToolInvoke(w, r)
	case agentgateway.PlatformBasePath + "/tools/result":
		h.serveAgentWorkerToolResult(w, r)
	case agentgateway.PlatformBasePath + "/context/fetch":
		h.serveAgentWorkerContextFetch(w, r)
	default:
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusNotFound, "not_found", "unknown platform endpoint", false))
	}
}

// authenticate validates the shared service identity, contract version and
// required user delegation. A service token never replaces delegation here.
func (h *AgentWorkerPlatform) authenticate(r *http.Request) (agentgateway.DelegationClaims, error) {
	claims, err := agentgatewayhttp.VerifyPlatformAuth(r, h.serviceToken, h.delegationKey, h.now(), h.skew, false)
	if err != nil {
		return agentgateway.DelegationClaims{}, err
	}
	return claims, nil
}

// agentWorkerScopeRef is the trusted scope target carried by platform calls.
type agentWorkerScopeRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// agentWorkerModelView is one allowed text model in the profile response.
type agentWorkerModelView struct {
	ID         string `json:"id"`
	Capability string `json:"capability"`
	// ContextWindow and MaxOutputTokens are the active revision's declared
	// token window. Undeclared fields are omitted; the platform limits never
	// synthesize a model window.
	ContextWindow   int `json:"context_window,omitempty"`
	MaxOutputTokens int `json:"max_output_tokens,omitempty"`
	// Reasoning is the active revision's protocol-neutral reasoning
	// declaration; absent when the revision does not declare one.
	Reasoning *logicalmodelapi.ReasoningCapability `json:"reasoning,omitempty"`
}

// agentWorkerToolView projects a live catalog spec into the profile response.
// The toolapi.Spec has no description field, so description stays empty; the
// name/version/schema/write/approval/cost fields match the offline export.
type agentWorkerToolView struct {
	Name         string           `json:"name"`
	Version      int              `json:"version"`
	Description  string           `json:"description"`
	InputSchema  json.RawMessage  `json:"input_schema"`
	OutputSchema json.RawMessage  `json:"output_schema"`
	Write        bool             `json:"write"`
	Approval     string           `json:"approval"`
	Cost         toolapi.CostHint `json:"cost"`
	Surfaces     []string         `json:"surfaces"`
	Scopes       []string         `json:"scopes"`
}

// agentWorkerSkillView projects one resolved skill into the internal platform
// profile response consumed by the Node worker.
type agentWorkerSkillView struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Version   string   `json:"version,omitempty"`
	VersionID string   `json:"version_id"`
	Summary   string   `json:"summary,omitempty"`
	EntryPath string   `json:"entry_path,omitempty"`
	Files     []string `json:"files"`
	Source    string   `json:"source"`
}

type agentWorkerProfileResponse struct {
	OwnerActive  bool                   `json:"owner_active"`
	ScopeEnabled bool                   `json:"scope_enabled"`
	Models       []agentWorkerModelView `json:"models"`
	Limits       AgentWorkerLimits      `json:"limits"`
	Tools        []agentWorkerToolView  `json:"tools"`
	Skills       []agentWorkerSkillView `json:"skills"`
}

// agentWorkerSkillScope maps a runtime scope type onto the skills capability's
// default scope vocabulary without aliasing platform onto global.
func agentWorkerSkillScope(scopeType string) string {
	switch scopeType {
	case "platform":
		return skillsapi.DefaultScopePlatform
	case "home":
		return skillsapi.DefaultScopeHome
	case "canvas":
		return skillsapi.DefaultScopeCanvas
	case "drama", "drama_episode":
		return skillsapi.DefaultScopeDrama
	default:
		return skillsapi.DefaultScopeGlobal
	}
}

type agentWorkerProfileRequest struct {
	OwnerUserID string               `json:"owner_user_id"`
	Scope       *agentWorkerScopeRef `json:"scope"`
}

// agentWorkerScopeEnabled is the closed list of scope types the platform
// serves. It is the only gate for profile scope resolution and invoke scope
// admission; declared tool scopes still decide which tools each scope sees.
func agentWorkerScopeEnabled(scopeType string) bool {
	switch scopeType {
	case "platform", "home", "asset", "canvas", "drama", "drama_episode":
		return true
	}
	return false
}

// agentWorkerScopeUsable reports whether one requested scope names a live
// platform scope. The platform scope is the owner's own platform workspace and
// only "self" is valid; every other enabled scope needs an id.
func agentWorkerScopeUsable(scope agentWorkerScopeRef) bool {
	if !agentWorkerScopeEnabled(scope.Type) {
		return false
	}
	if scope.Type == "platform" || scope.Type == "home" {
		return scope.ID == "self"
	}
	return strings.TrimSpace(scope.ID) != ""
}

// agentWorkerToolScopeMatches reports whether a tool explicitly declares the
// requested scope. Empty declared scopes are never a wildcard and a drama
// work-scoped tool is not implicitly exposed to drama_episode runs.
func agentWorkerToolScopeMatches(toolScopes []string, scopeType string) bool {
	scopeType = strings.TrimSpace(scopeType)
	if scopeType == "" {
		return false
	}
	for _, scope := range toolScopes {
		if strings.TrimSpace(scope) == scopeType {
			return true
		}
	}
	return false
}

// agentWorkerToolAllowedInScope applies the explicit scope declaration plus
// the platform read-only rule: under the platform scope only tools that do not
// write are exposed.
func agentWorkerToolAllowedInScope(spec toolapi.Spec, scopeType string) bool {
	scopeType = strings.TrimSpace(scopeType)
	if !agentWorkerScopeEnabled(scopeType) {
		return false
	}
	if !agentWorkerToolScopeMatches(spec.Scopes, scopeType) {
		return false
	}
	if scopeType == "platform" && spec.Write {
		return false
	}
	return true
}

// agentWorkerEffectiveScopes normalizes the scopes a tool explicitly declares.
// It never synthesizes an undeclared scope and never treats an empty list as
// a wildcard; an empty declaration stays empty.
func agentWorkerEffectiveScopes(declared []string, _ string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(declared))
	for _, scope := range declared {
		scope = strings.TrimSpace(scope)
		if scope == "" || seen[scope] {
			continue
		}
		seen[scope] = true
		out = append(out, scope)
	}
	sort.Strings(out)
	return out
}

// agentWorkerSkillFiles normalizes the resolved readable-file list for one
// skill view: trimmed, unique, sorted and always a JSON array.
func agentWorkerSkillFiles(files []string) []string {
	seen := make(map[string]bool, len(files))
	out := make([]string, 0, len(files))
	for _, file := range files {
		file = strings.TrimSpace(file)
		if file == "" || seen[file] {
			continue
		}
		seen[file] = true
		out = append(out, file)
	}
	sort.Strings(out)
	return out
}

// agentWorkerEffectiveSurfaces defaults an undeclared surface list to the only
// surface the old catalog served: the agent surface.
func agentWorkerEffectiveSurfaces(declared []string) []string {
	if len(declared) == 0 {
		return []string{"agent"}
	}
	out := make([]string, 0, len(declared))
	for _, surface := range declared {
		if trimmed := strings.TrimSpace(surface); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return []string{"agent"}
	}
	sort.Strings(out)
	return out
}

func agentWorkerToolViewFromSpec(spec toolapi.Spec, scopeType string) agentWorkerToolView {
	view := agentWorkerToolView{
		Name:         string(spec.Name),
		Version:      spec.Version,
		Description:  "",
		Write:        spec.Write,
		Approval:     spec.Approval.String(),
		Cost:         spec.Cost,
		Surfaces:     agentWorkerEffectiveSurfaces(spec.Surfaces),
		Scopes:       agentWorkerEffectiveScopes(spec.Scopes, scopeType),
		InputSchema:  append(json.RawMessage(nil), spec.InputSchema...),
		OutputSchema: append(json.RawMessage(nil), spec.OutputSchema...),
	}
	return view
}

func (h *AgentWorkerPlatform) serveAgentWorkerProfile(w http.ResponseWriter, r *http.Request) {
	claims, err := h.authenticate(r)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	var req agentWorkerProfileRequest
	if err := agentWorkerDecodeJSON(r, agentWorkerMaxProfileBodyBytes, &req); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	owner := strings.TrimSpace(req.OwnerUserID)
	if owner == "" {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "owner_user_id is required", false))
		return
	}
	if err := agentgateway.RequireDelegatedOwner(claims, owner); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if req.Scope == nil || strings.TrimSpace(req.Scope.Type) == "" {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "scope.type is required", false))
		return
	}
	scope := agentWorkerScopeRef{Type: strings.TrimSpace(req.Scope.Type), ID: strings.TrimSpace(req.Scope.ID)}
	if scope.ID == "" || len(scope.ID) > agentWorkerMaxScopeIDLength {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "scope.id is required", false))
		return
	}

	principal, err := h.owners.TaskPrincipal(r.Context(), owner)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		if errors.Is(err, identityapi.ErrDenied) || errors.Is(err, identityapi.ErrUnauthenticated) {
			agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, h.agentWorkerInactiveProfile())
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "owner directory is unavailable", true))
		return
	}
	if principal.Status != "active" || principal.UserID != owner {
		agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, h.agentWorkerInactiveProfile())
		return
	}

	allModels, err := h.models.Models(r.Context(), false)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "model catalog is unavailable", true))
		return
	}
	eligible := make([]logicalmodelapi.LogicalModel, 0, len(allModels))
	for _, model := range allModels {
		if model.Enabled && strings.EqualFold(strings.TrimSpace(model.Capability), "text") && strings.TrimSpace(model.Code) != "" {
			eligible = append(eligible, model)
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		if eligible[i].Code != eligible[j].Code {
			return eligible[i].Code < eligible[j].Code
		}
		return eligible[i].ID < eligible[j].ID
	})
	models := make([]agentWorkerModelView, 0, len(eligible))
	seenCodes := make(map[string]bool, len(eligible))
	for _, model := range eligible {
		// Node selects a model by its logical code; two revisions sharing a
		// code must not produce duplicate ids in the allowed list.
		if seenCodes[model.Code] {
			continue
		}
		seenCodes[model.Code] = true
		models = append(models, h.agentWorkerModelProjection(r.Context(), model))
	}

	scopeEnabled := false
	switch scope.Type {
	case "platform", "home":
		scopeEnabled = scope.ID == "self"
	default:
		scopeEnabled = agentWorkerScopeEnabled(scope.Type)
	}
	tools := make([]agentWorkerToolView, 0)
	if scopeEnabled && h.catalog != nil {
		for _, spec := range h.catalog.Catalog() {
			if !agentWorkerToolAllowedInScope(spec, scope.Type) {
				continue
			}
			tools = append(tools, agentWorkerToolViewFromSpec(spec, scope.Type))
		}
		sort.SliceStable(tools, func(i, j int) bool {
			if tools[i].Name != tools[j].Name {
				return tools[i].Name < tools[j].Name
			}
			return tools[i].Version < tools[j].Version
		})
	}
	skills := make([]agentWorkerSkillView, 0)
	if scopeEnabled && h.skills != nil {
		resolved, err := h.skills.ResolveSkills(r.Context(), principal, agentWorkerSkillScope(scope.Type))
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "skill catalog is unavailable", true))
			return
		}
		skills = make([]agentWorkerSkillView, 0, len(resolved.Items))
		for _, item := range resolved.Items {
			id := strings.TrimSpace(item.SkillID)
			if id == "" {
				continue
			}
			name := strings.TrimSpace(item.Name)
			if name == "" {
				name = id
			}
			skills = append(skills, agentWorkerSkillView{
				ID:        id,
				Name:      name,
				Version:   strings.TrimSpace(item.VersionLabel),
				VersionID: strings.TrimSpace(item.VersionID),
				Summary:   strings.TrimSpace(item.Summary),
				EntryPath: strings.TrimSpace(item.EntryPath),
				Files:     agentWorkerSkillFiles(item.Files),
				Source:    strings.TrimSpace(item.Source),
			})
		}
	}
	effectiveLimits := h.effectiveLimits(r.Context())
	agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerProfileResponse{
		OwnerActive: true, ScopeEnabled: scopeEnabled, Models: models,
		Limits: effectiveLimits, Tools: tools, Skills: skills,
	})
}

func (h *AgentWorkerPlatform) effectiveLimits(ctx context.Context) AgentWorkerLimits {
	limits := h.limits
	if h.policy == nil {
		return limits
	}
	pol := h.policy(ctx)
	if pol.MaxStepsPerTurn >= agentgatewayapi.MinMaxStepsPerTurn && pol.MaxStepsPerTurn <= agentgatewayapi.MaxMaxStepsPerTurn {
		limits.MaxSteps = pol.MaxStepsPerTurn
	}
	if pol.MaxToolCallsPerStep >= agentgatewayapi.MinMaxToolCallsPerStep && pol.MaxToolCallsPerStep <= agentgatewayapi.MaxMaxToolCallsPerStep {
		limits.MaxToolCallsPerStep = pol.MaxToolCallsPerStep
	}
	if pol.MaxQueuePerSession >= agentgatewayapi.MinMaxQueuePerSession && pol.MaxQueuePerSession <= agentgatewayapi.MaxMaxQueuePerSession {
		limits.MaxQueuePerSession = pol.MaxQueuePerSession
	}
	if pol.MaxQueuePerUser >= agentgatewayapi.MinMaxQueuePerUser && pol.MaxQueuePerUser <= agentgatewayapi.MaxMaxQueuePerUser {
		limits.MaxQueuePerUser = pol.MaxQueuePerUser
	}
	if pol.MaxTokensPerStep >= agentgatewayapi.MinMaxTokensPerStep && pol.MaxTokensPerStep <= agentgatewayapi.MaxMaxTokensPerStep {
		limits.MaxTokensPerStep = pol.MaxTokensPerStep
	}
	if pol.MaxCostMicrocredits >= agentgatewayapi.MinMaxCostMicrocredits && pol.MaxCostMicrocredits <= agentgatewayapi.MaxMaxCostMicrocredits {
		limits.MaxCostMicrocredits = pol.MaxCostMicrocredits
	}
	if pol.ContextWindow >= agentgatewayapi.MinContextWindow && pol.ContextWindow <= agentgatewayapi.MaxContextWindow {
		limits.ContextWindow = pol.ContextWindow
	}
	if pol.MaxReadCallsPerRun >= agentgatewayapi.MinMaxReadCallsPerRun && pol.MaxReadCallsPerRun <= agentgatewayapi.MaxMaxReadCallsPerRun {
		limits.MaxReadCallsPerRun = pol.MaxReadCallsPerRun
	}
	return limits
}

// agentWorkerModelProjection builds one model view from the active revision's
// declared reasoning and token-window blocks. Undeclared or unreadable
// declarations stay absent; the blocks are already validated when the
// immutable revision is published, and no value is derived from the platform
// limits.
func (h *AgentWorkerPlatform) agentWorkerModelProjection(ctx context.Context, model logicalmodelapi.LogicalModel) agentWorkerModelView {
	view := agentWorkerModelView{ID: model.Code, Capability: "text"}
	if h.models == nil || model.ActiveRevisionID == "" {
		return view
	}
	revision, err := h.models.Revision(ctx, model.ActiveRevisionID)
	if err != nil {
		return view
	}
	if capability, present, err := reasoning.Parse(revision.CapabilitySpecJSON); err == nil && present {
		view.Reasoning = &capability
	}
	if declared, present, err := window.Parse(revision.CapabilitySpecJSON); err == nil && present {
		view.ContextWindow = declared.ContextWindow
		view.MaxOutputTokens = declared.MaxOutputTokens
	}
	return view
}

func (h *AgentWorkerPlatform) agentWorkerInactiveProfile() agentWorkerProfileResponse {
	return agentWorkerProfileResponse{
		OwnerActive: false, ScopeEnabled: false,
		Models: []agentWorkerModelView{}, Limits: h.limits, Tools: []agentWorkerToolView{},
		Skills: []agentWorkerSkillView{},
	}
}

// agentWorkerDecodeJSON reads one bounded strict JSON body: unknown fields and
// trailing values are rejected so a client cannot smuggle an alternate shape.
func agentWorkerDecodeJSON(r *http.Request, maxBytes int64, dst any) error {
	if r == nil || r.Body == nil {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "request body is required", false)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "request body could not be read", false)
	}
	if int64(len(body)) > maxBytes {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "request body is too large", false)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "request body is invalid", false)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "request body has trailing content", false)
	}
	return nil
}
