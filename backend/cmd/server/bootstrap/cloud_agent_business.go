package bootstrap

import (
	"yingce/backend/internal/drama"

	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"strings"
	"yingce/backend/internal/agent/capabilitiesview"
	"yingce/backend/internal/agent/capability"
	"yingce/backend/internal/agent/checkpointpatch"
	agentregistry "yingce/backend/internal/agent/registry"
	"yingce/backend/internal/agent/scopememory"
	"yingce/backend/internal/agent/sessionmemory"
	"yingce/backend/internal/agent/sessionpresence"
	"yingce/backend/internal/agent/sessionprewarm"
	"yingce/backend/internal/agentmemory"
	"yingce/backend/internal/agentmemory/document"
	"yingce/backend/internal/agentprofiles"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/tools"

	"context"
	"fmt"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/canvascommand/facade"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/shortplay"
)

func (s *Host) agentBusinessOwner(userID string, req CloudAgentRequest) (*model.CanvasProject, error) {
	definition, err := s.ResolveAgentDefinition(agentBusinessScope(req).Type, req.AgentDefinitionID)
	if err != nil {
		return nil, err
	}
	return s.authorizeAgentDefinition(definition, userID, req)
}
func (s *Host) authorizeAgentDefinition(definition AgentDefinition, userID string, req CloudAgentRequest) (*model.CanvasProject, error) {
	if err := capability.AuthorizeUserSkills(definition.AllowUserSkills, req.SkillIDs); err != nil {
		return nil, err
	}
	if definition.authorize == nil {
		return nil, agentregistry.ErrUnavailable
	}
	return definition.authorize(s, userID, req)
}
func agentBuiltinObjectAuthorizer(businessType string) agentObjectAuthorizer {
	switch businessType {
	case "canvas":
		return (*Host).authorizeCanvasAgent
	case "drama":
		return (*Host).authorizeDramaAgent
	case AgentPlatformBusinessType:
		return (*Host).authorizePlatformAgent
	default:
		return nil
	}
}
func (s *Host) authorizeDramaAgent(userID string, req CloudAgentRequest) (*model.CanvasProject, error) {
	return nil, drama.AuthorizeAgent(drama.AgentAuthorizationPort{
		Owned: func(userID, projectID string) error { _, _, err := s.OwnedDrama(userID, projectID); return err },
		Episode: func(projectID, episodeID string) error {
			_, err := s.repo.DramaEpisode(projectID, episodeID)
			return err
		},
		Missing: func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) },
	}, userID, agentBusinessScope(req).ID, req.DramaEpisodeID)
}
func (s *Host) authorizeCanvasAgent(userID string, req CloudAgentRequest) (*model.CanvasProject, error) {
	return canvas.AuthorizeAgent(canvas.AgentAuthorizationPort{Read: s.repo.CanvasProjectForUser, Missing: func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }}, userID, agentBusinessScope(req).ID)
}
func (s *Host) authorizePlatformAgent(userID string, req CloudAgentRequest) (*model.CanvasProject, error) {
	scope := agentBusinessScope(req)
	return nil, platform.AuthorizeAgent(userID, scope.Type, scope.ID)
}

type AgentCanvasPresence = canvas.AgentPresence

var cloudAgentPresenceNodeIDs = func(call cloudAgentCall) []string { return sessionpresence.NodeIDs(call.Function.Arguments) }

func cloudAgentPresencePhase(name string) string {
	return sessionpresence.Phase(name, canvasruntime.WriteTool(name), cloudAgentReadToolReadOnly(name))
}
func (s *Host) publishCloudAgentToolPresence(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) {
	if s == nil || run == nil || state == nil {
		return
	}
	sessionpresence.Publish(s.AgentPresencePublisher, run.UserID, run.ID, state.Request.CanvasID, call.Function.Name, call.Function.Arguments,
		sessionpresence.ToolFacts{Write: canvasruntime.WriteTool(call.Function.Name), ReadOnly: cloudAgentReadToolReadOnly(call.Function.Name), Director: call.Function.Name == canvasruntime.DirectorTool, WriteCall: canvasruntime.WriteCall(call)})
}
func (s *Host) publishCloudAgentIdle(userID, runID, canvasID string) {
	if s == nil {
		return
	}
	sessionpresence.Idle(s.AgentPresencePublisher, userID, runID, canvasID)
}

const cloudAgentMemoryContextSource = sessionmemory.ContextSource

type agentMemoryOperation = document.Operation
type AgentMemoryDocChange = document.Change
type cloudAgentMemorySnapshot = sessionmemory.Snapshot

const (
	agentMemoryOutcomeApplied   = document.OutcomeApplied
	agentMemoryOutcomePending   = document.OutcomePending
	agentMemoryOutcomeUnchanged = document.OutcomeUnchanged
	agentMemoryCallsPerRun      = document.CallsPerRun
	agentMemoryReasonMaxRunes   = document.ReasonMaxRunes
	agentMemoryOpsMax           = document.OpsMax
	agentMemoryEntryMaxRunes    = document.EntryMaxRunes
)

var agentMemoryValidateText = agentmemory.ValidateText
var agentMemorySnapshotText = document.SnapshotText
var agentMemoryNudge = document.ShouldNudge

func cloudAgentAttachMemorySnapshot(canonical *canonicalAgentRequest, memory cloudAgentMemorySnapshot) {
	if canonical == nil {
		return
	}
	canonical.Messages = sessionmemory.AttachSnapshotMessages(canonical.Messages, memory,
		func(message map[string]any) string { return stringField(message, cloudAgentContextSourceKey) },
		func(snapshot sessionmemory.Snapshot) map[string]any {
			return map[string]any{"role": "user", "content": snapshot.Text, cloudAgentContextSourceKey: cloudAgentMemoryContextSource}
		})
}

type (
	AgentMemoryDocumentView       = document.View
	AgentMemoryDocumentAdminView  = document.AdminView
	AgentMemoryDocRevisionView    = document.RevisionView
	AgentMemoryEntryInput         = document.EntryInput
	AgentMemoryDocUpdateRequest   = document.UpdateRequest
	AgentMemoryDocSettingsRequest = document.SettingsRequest
	AgentMemoryDocDecisionRequest = document.DecisionRequest
)

func (s *Host) AgentMemoryDocument(userID string) (AgentMemoryDocumentView, error) {
	return s.memoryDocuments().Document(userID)
}
func (s *Host) UpdateAgentMemoryDocumentSettings(userID string, req AgentMemoryDocSettingsRequest) (AgentMemoryDocumentView, error) {
	return s.memoryDocuments().UpdateSettings(userID, req)
}
func (s *Host) UpdateAgentMemoryDocument(userID string, req AgentMemoryDocUpdateRequest) (AgentMemoryDocumentView, error) {
	return s.memoryDocuments().Update(userID, req)
}
func (s *Host) AgentMemoryDocumentRevisions(userID, status string, limit int) ([]AgentMemoryDocRevisionView, error) {
	return s.memoryDocuments().Revisions(userID, status, limit)
}
func (s *Host) UndoAgentMemoryRevision(userID, revisionID string) (AgentMemoryDocumentView, error) {
	return s.memoryDocuments().Undo(userID, revisionID)
}
func (s *Host) DecideAgentMemoryRevision(userID, revisionID string, req AgentMemoryDocDecisionRequest) (AgentMemoryDocumentView, error) {
	return s.memoryDocuments().Decide(userID, revisionID, req)
}

type (
	AgentModelRequirements     = agentprofiles.ModelRequirements
	AgentContextCompactionAPI  = agentprofiles.ContextCompactionAPI
	AgentPanelControlsView     = agentprofiles.PanelControlsView
	AgentPanelCapabilitiesView = agentprofiles.PanelCapabilitiesView
	AgentWebSearchFeatureView  = agentprofiles.WebSearchFeatureView
	AgentFeaturesView          = agentprofiles.FeaturesView
	AgentCreditsBudgetView     = agentprofiles.CreditsBudgetView
	AgentStepsBudgetView       = agentprofiles.StepsBudgetView
	AgentGenerationBudgetView  = agentprofiles.GenerationBudgetView
	AgentBudgetsView           = agentprofiles.BudgetsView
)
type AgentCapabilitiesView = capabilitiesview.AgentCapabilitiesView

var defaultAgentProfiles = capabilitiesview.DefaultProfiles

type agentProfilePromptSource = capabilitiesview.PromptSource

var profilePromptSource = capabilitiesview.ProfilePromptSource

func (s *Host) agentCapabilitiesProjection() *capabilitiesview.Service {
	return &capabilitiesview.Service{
		NormalizeScope: NormalizeAgentBusinessScope,
		PublicScope:    PublicAgentBusinessScope,
		ResolveDefinition: func(business, id string) (agentprofiles.Definition, error) {
			d, err := s.ResolveAgentDefinition(business, id)
			return d.definition(), err
		},
		AuthorizeDefinition: func(id, userID string, req CloudAgentRequest) error {
			d, err := s.ResolveAgentDefinition(agentBusinessScope(req).Type, id)
			if err != nil {
				return err
			}
			_, err = s.authorizeAgentDefinition(d, userID, req)
			return err
		},
		CompileDirectory: func(id string, req CloudAgentRequest, skills bool) (capability.Snapshot, []json.RawMessage, error) {
			d, err := s.ResolveAgentDefinition(agentBusinessScope(req).Type, id)
			if err != nil {
				return capability.Snapshot{}, nil, err
			}
			caps, tools, err := compileAgentRunCapabilityDirectory(d, req, skills)
			if err != nil {
				return caps, nil, err
			}
			raw := make([]json.RawMessage, 0, len(tools))
			for _, tool := range tools {
				v, err := json.Marshal(tool)
				if err != nil {
					return caps, nil, err
				}
				raw = append(raw, v)
			}
			return caps, raw, nil
		},
		DefaultSkills: s.AgentSkillDefaultsForBusiness, Availability: s.AgentAvailability, WebSearchEnabled: s.agentWebSearchEnabled,
		CapabilitySet: func() capabilitiesview.CapabilitySet {
			v := canvasruntime.CapabilitySetInfo()
			return capabilitiesview.CapabilitySet{Version: v.Version, Hash: v.Hash, Nodes: v.Nodes}
		},
	}
}
func (s *Host) AgentCapabilities(userID string, scope AgentBusinessScope, id string) (*AgentCapabilitiesView, error) {
	return s.agentCapabilitiesProjection().AgentCapabilities(userID, scope, id)
}
func agentPanelSurface(s *Host, d AgentDefinition, scope AgentBusinessScope, modes []string) (AgentPanelCapabilitiesView, AgentFeaturesView, AgentBudgetsView) {
	return capabilitiesview.PanelSurface(s.agentCapabilitiesProjection(), d.definition(), scope, modes)
}
func agentPanelSurfaceFromProfile(s *Host, p agentprofiles.Profile) (AgentPanelCapabilitiesView, AgentFeaturesView, AgentBudgetsView) {
	return capabilitiesview.PanelFromProfile(s.agentCapabilitiesProjection(), p)
}
func agentPanelSurfaceFromDefinition(s *Host, d AgentDefinition, scope AgentBusinessScope, modes []string) (AgentPanelCapabilitiesView, AgentFeaturesView, AgentBudgetsView) {
	return capabilitiesview.PanelFromDefinition(s.agentCapabilitiesProjection(), d.definition(), scope, modes)
}

type AgentDefinition struct {
	ID                 string
	Version            int
	BusinessType       string
	IsDefault          bool
	BusinessTools      []string
	SkillIDs           []string
	DefaultSkillScopes []string
	AllowUserSkills    bool
	MemoryPolicy       string
	InteractionPolicy  string
	ReadOnly           bool
	authorize          agentObjectAuthorizer
	tools              map[string]agentToolRegistration
}
type agentObjectAuthorizer func(*Host, string, CloudAgentRequest) (*model.CanvasProject, error)
type agentDefinitionVersion = agentprofiles.DefinitionKey
type agentDefinitionRegistry struct {
	core     *agentprofiles.DefinitionRegistry[AgentDefinition]
	latest   map[string]AgentDefinition
	versions map[agentDefinitionVersion]AgentDefinition
	tools    map[string]agentToolRegistration
}

var defaultAgentDefinitionRegistry *agentDefinitionRegistry

func init() {
	agentToolRegistry = builtinAgentToolRegistry()
	definitions := []AgentDefinition{}
	for _, meta := range agentregistry.BuiltinDefinitions() {
		definitions = append(definitions, agentDefinitionFromMeta(meta))
	}
	registry, err := newAgentDefinitionRegistry(definitions)
	if err != nil {
		panic(err)
	}
	defaultAgentDefinitionRegistry = registry
}
func newAgentDefinitionRegistry(definitions []AgentDefinition) (*agentDefinitionRegistry, error) {
	return newAgentRegistry(definitions, nil)
}
func newAgentRegistry(definitions []AgentDefinition, additionalTools []agentToolRegistration) (*agentDefinitionRegistry, error) {
	additional := make([]agentregistry.Tool[agentToolRegistration], 0, len(additionalTools))
	for _, tool := range additionalTools {
		additional = append(additional, agentRegistryTool(tool, nil))
	}
	core, tools, err := agentregistry.NewDefinitions(definitions, agentRegistryTools(agentToolRegistry, nil), additional, agentRegistryBindings())
	if err != nil {
		return nil, err
	}
	return &agentDefinitionRegistry{core: core, latest: core.Latest(), versions: core.Versions(), tools: agentRegistryPayloads(tools)}, nil
}
func (registry *agentDefinitionRegistry) add(definition AgentDefinition) error {
	return agentregistry.AddDefinition(registry.core, definition, agentRegistryTools(registry.tools, nil), agentRegistryBindings())
}
func agentDefinitionMeta(definition AgentDefinition) agentprofiles.DefinitionMeta {
	return definition.definition().Meta()
}
func (definition AgentDefinition) definition() agentprofiles.Definition {
	return agentprofiles.Definition{
		ID: definition.ID, Version: definition.Version, BusinessType: definition.BusinessType, IsDefault: definition.IsDefault,
		BusinessTools: definition.BusinessTools, SkillIDs: definition.SkillIDs, DefaultSkillScopes: definition.DefaultSkillScopes,
		AllowUserSkills: definition.AllowUserSkills, MemoryPolicy: definition.MemoryPolicy,
		InteractionPolicy: definition.InteractionPolicy, ReadOnly: definition.ReadOnly,
	}
}
func cloneAgentDefinition(definition AgentDefinition) AgentDefinition {
	meta := definition.definition().Clone()
	out := agentDefinitionFromMeta(meta)
	out.authorize, out.tools = definition.authorize, definition.tools
	return out
}
func (s *Host) agentDefinitionRegistry() *agentDefinitionRegistry {
	if s.agentDefinitions != nil {
		return s.agentDefinitions
	}
	return defaultAgentDefinitionRegistry
}
func (s *Host) ResolveAgentDefinition(businessType, definitionID string) (AgentDefinition, error) {
	return agentregistry.Resolve(s.agentDefinitionRegistry().core, businessType, definitionID)
}
func (s *Host) resolveFrozenAgentDefinition(snapshot *AgentCapabilitySnapshot) (AgentDefinition, error) {
	if snapshot == nil {
		return AgentDefinition{}, agentregistry.ErrUnavailable
	}
	return agentregistry.Frozen(s.agentDefinitionRegistry().core, snapshot.DefinitionID, snapshot.DefinitionVersion, snapshot.BusinessType, func(d AgentDefinition) agentprofiles.Definition {
		return d.definition()
	})
}
func agentDefinitionFromMeta(d agentprofiles.Definition) AgentDefinition {
	return AgentDefinition{ID: d.ID, Version: d.Version, BusinessType: d.BusinessType, IsDefault: d.IsDefault, BusinessTools: d.BusinessTools, SkillIDs: d.SkillIDs, DefaultSkillScopes: d.DefaultSkillScopes, AllowUserSkills: d.AllowUserSkills, MemoryPolicy: d.MemoryPolicy, InteractionPolicy: d.InteractionPolicy, ReadOnly: d.ReadOnly}
}
func agentRegistryPayloads(tools map[string]agentregistry.Tool[agentToolRegistration]) map[string]agentToolRegistration {
	out := make(map[string]agentToolRegistration, len(tools))
	for name, t := range tools {
		payload := t.Payload
		payload.order = t.Order
		out[name] = payload
	}
	return out
}
func agentRegistryBindings() agentregistry.Bindings[AgentDefinition, agentToolRegistration] {
	return agentregistry.Bindings[AgentDefinition, agentToolRegistration]{Definition: func(d AgentDefinition) agentregistry.Definition[bool] {
		return agentregistry.Definition[bool]{Definition: d.definition(), Authorized: d.authorize != nil || agentBuiltinObjectAuthorizer(d.BusinessType) != nil}
	}, Clone: cloneAgentDefinition, Bind: func(d AgentDefinition, tools map[string]agentregistry.Tool[agentToolRegistration]) AgentDefinition {
		d.tools = agentRegistryPayloads(tools)
		if d.authorize == nil {
			d.authorize = agentBuiltinObjectAuthorizer(d.BusinessType)
		}
		return d
	}}
}
func agentMemoryScope(scope AgentContextScope) scopememory.Scope {
	return scopememory.Scope{UserID: scope.UserID, Type: scope.Business.Type, ID: scope.Business.ID}
}
func (s *Host) loadAgentScopeMemory(scope AgentContextScope) (model.AgentScopeMemory, []model.AgentMemoryEntry, error) {
	return s.AgentScopeMemoryRuntime.Load(agentMemoryScope(scope))
}
func (s *Host) agentScopeMemorySnapshot(scope AgentContextScope) (cloudAgentMemorySnapshot, error) {
	v, err := s.AgentScopeMemoryRuntime.Freeze(agentMemoryScope(scope))
	return cloudAgentMemorySnapshot{Source: v.Source, Mode: v.Mode, Revision: v.Revision, Text: v.Text}, err
}
func (s *Host) agentWriteScopeMemory(scope AgentContextScope, runID, callID string, ops []document.Operation, reason string) (document.WriteOutcome, *document.CapacityDetail, error) {
	return s.AgentScopeMemoryRuntime.Write(agentMemoryScope(scope), runID, callID, ops, reason)
}
func (s *Host) tryAgentScopeMemoryWrite(scope AgentContextScope, runID, callID string, ops []document.Operation, reason string) (document.WriteOutcome, *document.CapacityDetail, error) {
	return s.AgentScopeMemoryRuntime.TryWrite(agentMemoryScope(scope), runID, callID, ops, reason)
}

type agentWebSearchSource = tools.WebSearchSource
type agentWebSearchResult = tools.WebSearchResult

func (s *Host) agentWebSearch(query string) (*agentWebSearchResult, error) {
	return s.AgentWebSearchRuntime.Search(query)
}

func (s *Host) cloudAgentHandleMemoryUpdate(_ *repository.Repository, userID, runID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if state == nil {
		return nil, kernel.BadAuthRequest("当前运行状态无效")
	}
	writer := sessionmemory.WriteFunc(func(req sessionmemory.WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error) {
		return s.writeCloudAgentMemory(req.UserID, req.RunID, state, req.CallID, req.Operations, req.Reason)
	})
	update, err := sessionmemory.Update(writer, &sessionmemory.RunView{ReadOnly: state.Request.ReadOnlyProfile, Mode: state.Request.MemoryMode, WriteCalls: state.MemoryWriteCalls, Scoped: state.Context != nil}, userID, runID, call.ID, call.Function.Arguments)
	state.MemoryWriteCalls = update.WriteCalls
	if update.Event != nil {
		payload, encodeErr := cloudAgentMemoryWireMap(update.Event)
		if encodeErr != nil {
			return nil, encodeErr
		}
		state.event(runID, "memory_updated", payload)
	}
	if update.Capacity != nil {
		payload, encodeErr := cloudAgentMemoryWireMap(update.Capacity)
		if encodeErr != nil {
			return nil, encodeErr
		}
		return payload, err
	}
	if update.Result == nil {
		return nil, err
	}
	payload, encodeErr := cloudAgentMemoryWireMap(update.Result)
	if encodeErr != nil {
		return nil, encodeErr
	}
	return payload, err
}
func (s *Host) writeCloudAgentMemory(userID, runID string, state *cloudAgentRuntime, callID string, ops []document.Operation, reason string) (document.WriteOutcome, *document.CapacityDetail, error) {
	if s == nil || state == nil {
		return document.WriteOutcome{}, nil, sessionmemory.ErrUnavailable
	}
	writer := sessionmemory.AuthorizedWriter{User: s.memoryDocuments(), Scoped: state.Context != nil, Scope: cloudAgentScopeMemoryWriter{service: s, state: state, userID: userID}}
	return writer.WriteMemory(sessionmemory.WriteRequest{UserID: userID, RunID: runID, CallID: callID, Operations: ops, Reason: reason, Scoped: state.Context != nil})
}
func cloudAgentMemoryWireMap(value any) (map[string]any, error) {
	switch typed := value.(type) {
	case *sessionmemory.ToolResult:
		fields := map[string]any{"status": typed.Status, "usage": typed.Usage, "changes": cloudAgentSessionMemoryChanges(typed.Changes), "text": typed.Text}
		if typed.Duplicates > 0 {
			fields["duplicates"] = typed.Duplicates
		}
		return fields, nil
	case *sessionmemory.CapacityResult:
		entries := make([]map[string]any, 0, len(typed.Entries))
		for _, item := range typed.Entries {
			entries = append(entries, map[string]any{"id": item.ID, "section": item.Section, "text": item.Text})
		}
		return map[string]any{"usage": typed.Usage, "overBy": typed.OverBy, "entries": entries, "guidance": typed.Guidance}, nil
	case *sessionmemory.UpdatedEvent:
		return map[string]any{"status": typed.Status, "revisionId": typed.RevisionID, "summary": typed.Summary, "changes": cloudAgentSessionMemoryChanges(typed.Changes), "charCount": typed.CharCount, "capacity": typed.Capacity, "callId": typed.CallID, "text": typed.Text}, nil
	default:
		return nil, sessionmemory.ErrUnavailable
	}
}

type cloudAgentScopeMemoryWriter struct {
	service *Host
	state   *cloudAgentRuntime
	userID  string
}

func (w cloudAgentScopeMemoryWriter) RequireIsolatedMemory() error {
	return agentRequireIsolatedContext(w.state.Context, w.userID, agentBusinessScope(w.state.Request))
}
func (w cloudAgentScopeMemoryWriter) ScopeMemorySource() string { return w.state.Context.Memory.Source }
func (w cloudAgentScopeMemoryWriter) RequireBusinessOwner() error {
	_, err := w.service.agentBusinessOwner(w.userID, w.state.Request)
	return err
}
func (w cloudAgentScopeMemoryWriter) WriteScopeMemory(req sessionmemory.WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error) {
	return w.service.agentWriteScopeMemory(w.state.Context.Scope, req.RunID, req.CallID, req.Operations, req.Reason)
}
func cloudAgentSessionMemoryChanges(changes []sessionmemory.Change) []any {
	items := make([]any, 0, len(changes))
	for _, change := range changes {
		item := map[string]any{"kind": change.Kind, "id": change.ID, "section": change.Section}
		if change.Before != "" {
			item["before"] = change.Before
		}
		if change.After != "" {
			item["after"] = change.After
		}
		items = append(items, item)
	}
	return items
}

func (s *Host) cloudAgentPrewarmBeforeFingerprint(draft *cloudAgentRunDraft) error {
	declared, err := sessionprewarm.BeforeFingerprint(runops.PrewarmCompiler{}, &draft.req, draft.parentID)
	draft.prewarmDeclared = declared
	return err
}

func (s *Host) cloudAgentPrewarmAdmit(draft *cloudAgentRunDraft) error {
	compiled := cloudAgentToolNameSet(draft.req)
	var names, readOnly []string
	for name := range compiled {
		names = append(names, name)
	}
	for _, item := range draft.req.PrewarmItems {
		if runops.ReadToolReadOnly(item.Tool) {
			readOnly = append(readOnly, item.Tool)
		}
	}
	return sessionprewarm.Admit(&draft.req, draft.prewarmDeclared, names, readOnly)
}

func (s *Host) cloudAgentPrewarmExecute(userID string, req CloudAgentRequest, program string, items []CloudAgentPrewarmTool, strict bool, skills []cloudAgentSkill) ([]map[string]any, map[string]cloudAgentCachedToolResult, *cloudAgentCanvasReadLedger, error) {
	canvasID := strings.TrimSpace(req.CanvasID)
	session := runops.PrewarmSession[*cloudAgentRuntime]{
		Current: &cloudAgentRuntime{RuntimeRunID: "prewarm", SkillRuntimeMode: cloudAgentSkillRuntimeNative, Request: req, Skills: skills, Decisions: map[string]string{}},
		Clone: func(state *cloudAgentRuntime) (*cloudAgentRuntime, error) {
			raw, err := json.Marshal(state)
			if err != nil {
				return nil, err
			}
			next := &cloudAgentRuntime{}
			if err := json.Unmarshal(raw, next); err != nil {
				return nil, err
			}
			next.Request.ReadOnlyProfile, next.Request.PrewarmItems = state.Request.ReadOnlyProfile, state.Request.PrewarmItems
			return next, nil
		},
		Execute: func(state *cloudAgentRuntime, item CloudAgentPrewarmTool, id string) (sessionprewarm.StagedRead, error) {
			call := cloudAgentCall{ID: id}
			call.Function.Name, call.Function.Arguments = item.Tool, item.Arguments
			var result any
			var outcomes []runops.OpOutcome
			var err error
			if item.Tool == "canvas" {
				var compiled *runops.Program
				compiled, err = runops.CompileReadPrewarm(call)
				if err == nil && (state == nil || state.Request.CanvasID != canvasID) {
					err = runops.ErrUnavailable
				}
				if err == nil {
					var checkpoint json.RawMessage
					checkpoint, err = json.Marshal(state)
					if err == nil {
						ports := runops.ReadPrewarmPorts{
							FacadePortsFactory: func(scope runops.FacadeScope, owned *runops.FacadeState) (runops.FacadePorts, error) {
								if s == nil || s.AgentCanvasFacadeForStore == nil {
									return runops.FacadePorts{}, runops.ErrUnavailable
								}
								return s.AgentCanvasFacadeForStore(s.repo, scope, owned)
							},
							Current: func() (json.RawMessage, error) { return json.Marshal(state) },
							Apply:   func(changes []checkpointpatch.Change) error { return cloudAgentApplyCheckpointChanges(state, changes) },
							Emit: func(event runops.FacadeEvent) error {
								state.event(event.RunID, event.Kind, canvasReadPortObject(event.Payload))
								return nil
							},
						}
						scope := runops.FacadeScope{
							UserID: userID, CanvasID: canvasID, RunID: state.RuntimeRunID,
							PermissionMode: state.Request.PermissionMode, Call: call, Step: state.Step, CallIndex: state.CallIndex,
							Policy: platform.RuntimePolicySetting{},
						}
						result, outcomes, err = runops.ExecuteReadPrewarm(context.Background(), scope, checkpoint, ports, call, compiled)
					}
				}
			} else {
				result, err = cloudAgentReadToolCached(s.repo, userID, state, call, s)
			}
			return sessionprewarm.StagedRead{Result: func() (json.RawMessage, error) { return sessionprewarm.Marshal(result) }, Failure: func(source string) error { return runops.PrewarmFailure(source, outcomes, err) }}, err
		},
		CloneFailure: func(source string, err error) error { return runops.PrewarmFailure(source, nil, err) },
		ProjectError: cloudAgentSafeToolError,
	}
	reader := session.StagedReader()
	entries, err := sessionprewarm.Execute(reader, runops.PrewarmCompiler{}, program, items, strict)
	if err != nil {
		return nil, nil, nil, err
	}
	results, err := runops.PrewarmToolResults(entries)
	if err != nil {
		return nil, nil, nil, err
	}
	return results, reader.Current.ToolReadResults, reader.Current.CanvasRead, nil
}

func (s *Host) prepareCloudAgentRunPrewarm(draft *cloudAgentRunDraft) error {
	items, cache, ledger, err := s.cloudAgentPrewarmExecute(draft.userID, draft.req,
		string(draft.req.Prewarm), draft.req.PrewarmItems, true, draft.skillSnapshots)
	if err != nil {
		return err
	}
	draft.prewarmCache, draft.prewarmLedger = cache, ledger
	state := &cloudAgentRuntime{}
	records, err := cloudAgentCanonicalPrewarmRecords(state, items, draft.req.PresetNote)
	if err != nil {
		return err
	}
	draft.prewarmSnapshotHashes = state.ServerSnapshotHashes
	if len(records) == 0 {
		return nil
	}
	last := len(draft.canonical.Messages)
	if last > 0 && stringField(draft.canonical.Messages[last-1], "role") == "user" {
		last--
	}
	messages := append([]map[string]any{}, draft.canonical.Messages[:last]...)
	messages = append(messages, records...)
	draft.canonical.Messages = append(messages, draft.canonical.Messages[last:]...)
	return nil
}

// Shared checkpoint/wire adapters; domain decisions execute through injected owners.
func applyStoryboardBindingMetadata(metadata, refs map[string]any, bindings []contract.ReferenceBinding) {
	meta, resources, err := canvasapp.ApplyStoryboardBindingMetadataRaw(mediaJSON(metadata), mediaJSON(refs), bindings)
	if err != nil {
		panic(fmt.Errorf("storyboard binding codec: %w", err))
	}
	var nextMeta, nextRefs map[string]any
	if err = logicalmodel.DecodeStateJSON(meta, &nextMeta); err != nil {
		panic(err)
	}
	if err = logicalmodel.DecodeStateJSON(resources, &nextRefs); err != nil {
		panic(err)
	}
	for k := range metadata {
		delete(metadata, k)
	}
	for k, v := range nextMeta {
		metadata[k] = v
	}
	for k := range refs {
		delete(refs, k)
	}
	for k, v := range nextRefs {
		refs[k] = v
	}
}

func shortplayApprovalPreview(preview shortplay.ApprovalPreview) agentadapter.MutationPreview {
	items := make([]agentadapter.MutationPreviewItem, 0, len(preview.Items))
	for _, item := range preview.Items {
		items = append(items, agentadapter.MutationPreviewItem{
			Operation: item.Operation, NodeTitle: item.NodeTitle, NodeType: item.NodeType,
			NodeTypeLabel: item.NodeTypeLabel, Summary: item.Summary,
		})
	}
	return agentadapter.MutationPreview{Kind: preview.Kind, Title: preview.Title, Description: preview.Description, Items: items}
}

func (s *Host) prepareCanvasOpApproval(run, current *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, policy platform.RuntimePolicySetting, repo *repository.Repository) error {
	if run == nil || current == nil {
		return runops.ErrUnavailable
	}
	session, _, _, err := s.canvasFacadeSession(run.UserID, state, call, policy, cloudAgentFacadeStoreFunc(func(scope runops.FacadeScope, owned *runops.FacadeState) (runops.FacadePorts, error) {
		if s.AgentCanvasFacadeForStore == nil {
			return runops.FacadePorts{}, runops.ErrUnavailable
		}
		return s.AgentCanvasFacadeForStore(repo, scope, owned)
	}), run.ID)
	if err != nil {
		return err
	}
	preview, cursor, err := facade.New(session.Container()).PrepareApproval(context.Background(), session.Context(), toFacadeCall(call), state.CanvasPlanState)
	if err != nil {
		return err
	}
	card, err := canvasruntime.FacadePreviewToApp(preview)
	if err != nil {
		return err
	}
	if state.Approval != nil {
		state.Approval.Preview = card
	}
	state.CanvasPlanState = cursor
	return cloudAgentSave(current, state)
}
