package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"yingce/backend/internal/agent/capabilitiesview"
	"yingce/backend/internal/agent/capability"
	"yingce/backend/internal/agent/checkpointpatch"
	agentregistry "yingce/backend/internal/agent/registry"
	"yingce/backend/internal/agent/scopememory"
	"yingce/backend/internal/agent/sessionmemory"
	"yingce/backend/internal/agent/sessionpresence"
	"yingce/backend/internal/agent/sessionprewarm"
	"yingce/backend/internal/agentmemory/document"
	"yingce/backend/internal/agentprofiles"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/canvascommand/facade"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	"yingce/backend/internal/tools"
)

func (s *Host) authorizeAgentDefinition(definition AgentDefinition, userID string, req CloudAgentRequest) (*model.CanvasProject, error) {
	return agentregistry.AuthorizeDefinition(definition.AllowUserSkills, req.SkillIDs, definition.authorize != nil, s, definition.authorize, userID, req)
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
type cloudAgentMemorySnapshot = sessionmemory.Snapshot

const (
	agentMemoryOutcomeApplied   = document.OutcomeApplied
	agentMemoryOutcomePending   = document.OutcomePending
	agentMemoryOutcomeUnchanged = document.OutcomeUnchanged
)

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

type AgentCapabilitiesView = capabilitiesview.AgentCapabilitiesView

var defaultAgentProfiles = capabilitiesview.DefaultProfiles

func (s *Host) agentCapabilitiesProjection() (*capabilitiesview.Service, error) {
	return capabilitiesview.NewService(capabilitiesview.DefinitionSource[AgentDefinition]{
		NormalizeScope: NormalizeAgentBusinessScope,
		PublicScope:    PublicAgentBusinessScope,
		BusinessScope:  agentBusinessScope,
		Resolve: func(business, id string) (AgentDefinition, error) {
			return s.ResolveAgentDefinition(business, id)
		},
		Project: func(definition AgentDefinition) agentprofiles.Definition {
			return definition.definition()
		},
		Authorize: func(definition AgentDefinition, userID string, req CloudAgentRequest) (*model.CanvasProject, error) {
			return s.authorizeAgentDefinition(definition, userID, req)
		},
		Compile: func(definition AgentDefinition, req CloudAgentRequest, skills bool) (capability.Snapshot, []json.RawMessage, error) {
			capabilities, tools, err := compileAgentRunCapabilityDirectory(definition, req, skills)
			if err != nil {
				return capabilities, nil, err
			}
			raw := make([]json.RawMessage, 0, len(tools))
			for _, tool := range tools {
				encoded, err := json.Marshal(tool)
				if err != nil {
					return capabilities, nil, err
				}
				raw = append(raw, encoded)
			}
			return capabilities, raw, nil
		},
		DefaultSkills: s.AgentSkillDefaultsForBusiness, Availability: s.AgentAvailability, WebSearchEnabled: s.agentWebSearchEnabled,
		CapabilitySet: func() capabilitiesview.CapabilitySet {
			v := canvasruntime.CapabilitySetInfo()
			return capabilitiesview.CapabilitySet{Version: v.Version, Hash: v.Hash, Nodes: v.Nodes}
		},
	})
}
func (s *Host) AgentCapabilities(userID string, scope AgentBusinessScope, id string) (*AgentCapabilitiesView, error) {
	projection, err := s.agentCapabilitiesProjection()
	if err != nil {
		return nil, err
	}
	return projection.AgentCapabilities(userID, scope, id)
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
func (s *Host) agentScopeMemorySnapshot(scope AgentContextScope) (cloudAgentMemorySnapshot, error) {
	v, err := s.AgentScopeMemoryRuntime.Freeze(agentMemoryScope(scope))
	return cloudAgentMemorySnapshot{Source: v.Source, Mode: v.Mode, Revision: v.Revision, Text: v.Text}, err
}
func (s *Host) agentWriteScopeMemory(scope AgentContextScope, runID, callID string, ops []document.Operation, reason string) (document.WriteOutcome, *document.CapacityDetail, error) {
	return s.AgentScopeMemoryRuntime.Write(agentMemoryScope(scope), runID, callID, ops, reason)
}

type agentWebSearchResult = tools.WebSearchResult

func (s *Host) agentWebSearch(query string) (*agentWebSearchResult, error) {
	return s.AgentWebSearchRuntime.Search(query)
}

func (s *Host) cloudAgentHandleMemoryUpdate(_ *repository.Repository, userID, runID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if state == nil {
		return nil, kernel.BadAuthRequest("当前运行状态无效")
	}
	writer := sessionmemory.AuthorizedWriter{
		User:   s.memoryDocuments(),
		Scoped: state.Context != nil,
		Scope: cloudAgentMemoryScopeWriter{
			requireIsolated: func() error {
				return agentRequireIsolatedContext(state.Context, userID, agentBusinessScope(state.Request))
			},
			source: state.Context.Memory.Source,
			requireOwner: func() error {
				request := state.Request
				definition, err := s.ResolveAgentDefinition(agentBusinessScope(request).Type, request.AgentDefinitionID)
				if err != nil {
					return err
				}
				_, err = s.authorizeAgentDefinition(definition, userID, request)
				return err
			},
			write: func(req sessionmemory.WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error) {
				return s.agentWriteScopeMemory(state.Context.Scope, req.RunID, req.CallID, req.Operations, req.Reason)
			},
		},
	}
	runState := cloudAgentMemoryRunState{state: state, runID: runID}
	wire, err := sessionmemory.ApplyUpdate(writer, runState, userID, runID, call.ID, call.Function.Arguments)
	if wire.Capacity != nil {
		return cloudAgentMemoryWirePayload(wire.Capacity), err
	}
	if wire.Result != nil {
		return cloudAgentMemoryWirePayload(wire.Result), err
	}
	return nil, err
}

// cloudAgentMemoryWirePayload restores the map shape the receipt scrubber and
// model transcript expect; the owner keeps the exact wire fields and ordering.
func cloudAgentMemoryWirePayload(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	return payload
}

// cloudAgentMemoryScopeWriter is the scoped authorization surface. It carries
// closures rather than *Host so the adapter does not pass the repository across
// a boundary; user writes still go through document.Service.
type cloudAgentMemoryScopeWriter struct {
	requireIsolated func() error
	source          string
	requireOwner    func() error
	write           func(sessionmemory.WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error)
}

func (w cloudAgentMemoryScopeWriter) RequireIsolatedMemory() error { return w.requireIsolated() }
func (w cloudAgentMemoryScopeWriter) ScopeMemorySource() string    { return w.source }
func (w cloudAgentMemoryScopeWriter) RequireBusinessOwner() error  { return w.requireOwner() }
func (w cloudAgentMemoryScopeWriter) WriteScopeMemory(req sessionmemory.WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error) {
	return w.write(req)
}

type cloudAgentMemoryRunState struct {
	state *cloudAgentRuntime
	runID string
}

func (w cloudAgentMemoryRunState) MemoryRunView() sessionmemory.RunView {
	return sessionmemory.RunView{ReadOnly: w.state.Request.ReadOnlyProfile, Mode: w.state.Request.MemoryMode, WriteCalls: w.state.MemoryWriteCalls, Scoped: w.state.Context != nil}
}
func (w cloudAgentMemoryRunState) SetMemoryWriteCalls(calls int) { w.state.MemoryWriteCalls = calls }
func (w cloudAgentMemoryRunState) EmitMemoryUpdated(raw json.RawMessage) error {
	if w.state == nil {
		return sessionmemory.ErrUnavailable
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	w.state.event(w.runID, "memory_updated", payload)
	return nil
}

func (s *Host) cloudAgentPrewarmBeforeFingerprint(draft *cloudAgentRunDraft) error {
	declared, err := sessionprewarm.BeforeFingerprint(runops.PrewarmCompiler{}, &draft.req, draft.parentID)
	draft.prewarmDeclared = declared
	return err
}

func (s *Host) cloudAgentPrewarmAdmit(draft *cloudAgentRunDraft) error {
	return sessionprewarm.AdmitRequest(&draft.req, draft.prewarmDeclared, cloudAgentToolNameSet(draft.req), runops.ReadToolReadOnly)
}

func (s *Host) cloudAgentPrewarmExecute(userID string, req CloudAgentRequest, program string, items []CloudAgentPrewarmTool, strict bool, skills []cloudAgentSkill) ([]map[string]any, map[string]cloudAgentCachedToolResult, *cloudAgentCanvasReadLedger, error) {
	canvasID := strings.TrimSpace(req.CanvasID)
	session := runops.PrewarmSession[*cloudAgentRuntime]{
		Current: &cloudAgentRuntime{RuntimeRunID: "prewarm", SkillRuntimeMode: cloudAgentSkillRuntimeNative, Request: req, Skills: skills, Decisions: map[string]string{}},
		Clone: func(state *cloudAgentRuntime) (*cloudAgentRuntime, error) {
			return sessionprewarm.CloneJSON(state, func(next, current *cloudAgentRuntime) {
				next.Request.ReadOnlyProfile, next.Request.PrewarmItems = current.Request.ReadOnlyProfile, current.Request.PrewarmItems
			})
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
	draft.canonical.Messages = sessionprewarm.InsertMessages(draft.canonical.Messages, records, func(message map[string]any) bool {
		return stringField(message, "role") == "user"
	})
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
