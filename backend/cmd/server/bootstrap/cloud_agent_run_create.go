package bootstrap

import (
	"yingce/backend/internal/agent/promptcontract"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/readprojection"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/generation"

	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"yingce/backend/internal/agent/runlife"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/billing"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/correlation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

type cloudAgentRunDraft struct {
	userID, parentID      string
	ids                   correlation.IDs
	scope                 *cloudAgentRunScope
	req                   CloudAgentRequest
	canvas                *model.CanvasProject
	id, conversationID    string
	linkedParentID        string
	fingerprint           string
	history               []providerTextMessage
	creativeAnchor        cloudAgentCreativeAnchor
	inheritedPlan         []cloudAgentPlanItem
	inheritedUsage        *cloudAgentTokenAnchor
	workspace             WorkspaceSnapshot
	skillSnapshots        []cloudAgentSkill
	contextSnapshot       AgentContextSnapshot
	definition            AgentDefinition
	capabilities          AgentCapabilitySnapshot
	canvasSummary         string
	system                string
	policy                cloudAgentPolicySnapshot
	state                 cloudAgentState
	canonical             canonicalAgentRequest
	tools                 []map[string]any
	advertisedNames       []string
	prewarmDeclared       bool
	prewarmCache          map[string]cloudAgentCachedToolResult
	prewarmLedger         *cloudAgentCanvasReadLedger
	prewarmSnapshotHashes map[string]string
	resolvedFingerprint   string
	conversationFacts     *cloudAgentConversationFacts
}

func (s *Host) createCloudAgentRunScoped(ctx context.Context, userID string, req CloudAgentRequest, parentID string, scope *cloudAgentRunScope) (*CloudAgentRun, error) {
	draft := &cloudAgentRunDraft{userID: userID, parentID: parentID, scope: scope, req: req, ids: correlation.IDsFrom(ctx)}
	return runlife.Create(draft, runlife.Creation[cloudAgentRunDraft, *CloudAgentRun]{
		Check: s.checkCloudAgentRunRequest, PrewarmBeforeIdentity: s.cloudAgentPrewarmBeforeFingerprint, Identify: s.identifyCloudAgentDraft,
		Lookup: func(d *cloudAgentRunDraft) (runlife.Existing[*CloudAgentRun], error) {
			ref, err := s.cloudAgentRunRefFor(d.userID, d.id)
			if err != nil {
				return runlife.Existing[*CloudAgentRun]{}, err
			}
			return runlife.Existing[*CloudAgentRun]{Fingerprint: ref.State.Fingerprint, Read: func() (*CloudAgentRun, error) { return s.CloudAgentRun(d.userID, ref.Identity.ID) }}, nil
		}, Missing: func(err error) bool {
			var appErr *kernel.AppError
			return errors.As(err, &appErr) && appErr.Status == 404
		},
		Fingerprint: func(d *cloudAgentRunDraft) string { return d.fingerprint }, AdmitSDK: func(d *cloudAgentRunDraft) error { return agentSDKAdmissionEnabled(d.req) },
		HasParent: func(d *cloudAgentRunDraft) bool { return d.parentID != "" }, Inherit: s.inheritCloudAgentParent, Freeze: s.freezeCloudAgentRunInputs, Prompt: s.buildCloudAgentRunPrompt, Admit: s.admitCloudAgentRun, IdempotencyConflict: agentIdempotencyConflict,
	})
}
func (s *Host) identifyCloudAgentDraft(draft *cloudAgentRunDraft) error {
	draft.id = cloudAgentID(draft.userID, draft.req.IdempotencyKey)
	draft.conversationID = s.cloudAgentConversationIDFor(draft.userID, draft.id, draft.parentID)
	draft.linkedParentID = draft.parentID
	if draft.scope != nil && draft.scope.ConversationID != "" {
		draft.conversationID = draft.scope.ConversationID
		draft.linkedParentID = draft.scope.ParentID
	}
	draft.fingerprint = cloudAgentFingerprint(draft.req, draft.parentID)
	return nil
}
func (s *Host) inheritCloudAgentParent(draft *cloudAgentRunDraft) error {
	userID, parentID := draft.userID, draft.parentID
	parentRef, parentErr := s.cloudAgentRunRefFor(userID, parentID)
	if parentErr != nil {
		return parentErr
	}
	if err := runlife.ValidateParent(runlife.ParentFacts{
		SameScope:      agentBusinessScope(parentRef.State.Request) == agentBusinessScope(draft.req),
		SameDefinition: !cloudAgentParentDefinitionMismatch(parentRef.State.Capabilities, draft.definition.ID), Status: parentRef.Identity.Status,
		RequireContext: func() error {
			return agentRequireIsolatedContext(parentRef.State.Context, userID, agentBusinessScope(draft.req))
		},
	}); err != nil {
		return err
	}

	superseded := s.cloudAgentParentCanBeSuperseded(userID, parentID)
	parentRun, err := s.CloudAgentRun(userID, parentID, CloudAgentRunViewOptions{EventLimit: cloudAgentContinuationEventLimit})
	if err != nil {
		return err
	}
	if superseded {
		if err := s.archiveSupersededCloudAgentParent(userID, parentID, parentRun); err != nil {
			return err
		}
	} else if err := runlife.ValidateParentFinished(parentRun.Status, parentRun.CleanupPending); err != nil {
		return err
	}
	parentExecution, err := s.repo.CloudAgent(userID, parentID)
	if err != nil {
		return err
	}
	parentState, err := cloudAgentDecode(parentExecution)
	if err != nil {
		return kernel.WrapAppError(409, "上一轮 Agent 历史记录不完整，无法继续对话；请新建对话", err)
	}
	if parentState.RunContext != nil {
		draft.conversationFacts = parentState.RunContext.Conversation
	}
	if err := s.validateCloudAgentDraftSkillMount(draft, parentExecution, parentState); err != nil {
		return err
	}
	draft.creativeAnchor = parentState.CreativeAnchor
	draft.inheritedPlan = parentState.Plan
	draft.inheritedUsage = cloudAgentInheritedTokenAnchor(&parentState, draft.req)
	parentPrompt := parentState.Request.Prompt
	if parentRef.LegacyTask != nil && strings.TrimSpace(parentRef.LegacyTask.Prompt) != "" {
		parentPrompt = parentRef.LegacyTask.Prompt
	}
	history := parentState.TextHistory
	if history == nil {
		history = cloudAgentLegacyHistory(parentState.Canonical.Messages, parentPrompt)
	}
	text, context, err := cloudAgentContinuationReply(parentRef.LegacyTask, parentRun)
	if err != nil {
		return err
	}
	history = cloudAgentContinuationHistory(history, parentState, parentPrompt, text)
	if strings.TrimSpace(context) != "" {
		history = append(history, providerTextMessage{Role: "user", Content: context, AgentContextSource: "continuation"})
	}
	draft.history = history
	return nil
}
func (s *Host) archiveSupersededCloudAgentParent(userID, parentID string, parentRun *CloudAgentRun) error {
	parentExecution, execErr := s.repo.CloudAgent(userID, parentID)
	if execErr != nil {
		return execErr
	}
	if !cloudAgentRunTerminal(parentExecution.Status) {
		if err := s.terminateCloudAgent(parentExecution, "本轮使用旧版执行合同，已归档；请在新一轮继续对话"); err != nil {
			return err
		}
		parentRun.Status = "failed"
	}
	log.Printf("agent run %s cannot resume after a contract change; archived and continuing in a new turn", parentID)
	return nil
}
func (s *Host) freezeCloudAgentRunInputs(draft *cloudAgentRunDraft) error {
	return runlife.FreezeInputs(runlife.FreezePorts{
		History: draft.history, SetHistory: func(history []generation.TextMessage) { draft.history = history },
		FreezeAnchor: func() error {
			var err error
			draft.creativeAnchor, err = canvasruntime.FreezeRunAnchor(s.repo, draft.userID, draft.canvas, draft.req.Prompt, draft.creativeAnchor, readprojection.Default())
			return err
		},
		Features: func() error {
			draft.req.VisionEnabled = s.cloudAgentVisionEnabled(draft.req)
			draft.req.ShortplayEnabled = s.cloudAgentShortplayCanvas(draft.userID, draft.canvas)
			return nil
		},
		Workspace: func() error { return s.freezeCloudAgentRunWorkspace(draft) },
		Preset: func() error {
			var scopeSnapshots []cloudAgentSkill
			if draft.scope != nil {
				scopeSnapshots = draft.scope.PresetLookupSnapshots
			}
			snapshots, tools, err := s.cloudAgentPresetFreeze(cloudAgentPresetFreezeFacts{userID: draft.userID, parentID: draft.parentID, request: draft.req, skillSnapshots: draft.skillSnapshots, scopeSnapshots: scopeSnapshots, businessTools: draft.definition.BusinessTools})
			if err != nil {
				return err
			}
			draft.skillSnapshots = snapshots
			draft.definition.BusinessTools = tools
			return nil
		},
		ValidatePrewarm: func() error { return validateCloudAgentPrewarmProgram(string(draft.req.Prewarm)) },
		Context: func() error {
			context, err := s.LoadAgentContextSnapshot(AgentContextScope{UserID: draft.userID, Business: agentBusinessScope(draft.req)}, AgentContextPolicy{MemoryPolicy: draft.definition.MemoryPolicy})
			draft.contextSnapshot = context
			if err != nil {
				return err
			}
			draft.req.MemoryMode = context.Memory.Mode
			return nil
		},
		Search: func() error {
			enabled, err := s.agentWebSearchEnabled()
			draft.req.WebSearchEnabled = enabled
			return err
		},
		Directory: func() error {
			var err error
			draft.capabilities, draft.tools, err = compileAgentRunCapabilityDirectory(draft.definition, draft.req, len(draft.skillSnapshots) > 0)
			return err
		},
		AdmitPrewarm: func() error { return s.cloudAgentPrewarmAdmit(draft) },
		ModelTools:   func() error { return s.checkAgentModelToolSupport(draft.req, draft.id) },
		DirectoryIdentity: func() error {
			tools, err := marshalAgentToolSchemas(draft.tools)
			if err != nil {
				return err
			}
			draft.capabilities, err = runlife.FreezeDirectory(draft.capabilities, tools)
			return err
		},
		Summary: func() error {
			var err error
			draft.canvasSummary, err = canvasruntime.FreezeRunSummary(s.repo, draft.canvas, draft.req.ContextScope, draft.req.FocusNodeIDs)
			return err
		},
	})
}
func (s *Host) freezeCloudAgentRunWorkspace(draft *cloudAgentRunDraft) error {
	var selected []skills.SkillSelectionItem
	return runlife.FreezeWorkspace(runlife.WorkspaceFreezePorts{
		HasPrepared: draft.scope != nil && draft.scope.Workspace != nil, RequireWorkspace: agentBusinessScope(draft.req).Type == "canvas",
		Reuse: func() error {
			draft.workspace, draft.skillSnapshots = *draft.scope.Workspace, draft.scope.Skills
			return nil
		},
		FreezeWorkspace: func() error {
			var err error
			draft.workspace, err = s.FreezeWorkspaceSnapshot(draft.userID, draft.req.CanvasID)
			return err
		},
		SelectSkills: func() error { var err error; selected, err = s.isolatedAgentSkillSelection(draft); return err },
		FreezeSkills: func() error {
			var err error
			draft.skillSnapshots, err = s.freezeRunSkillSnapshots(draft.userID, selected)
			return err
		},
	})
}
func (s *Host) buildCloudAgentRunPrompt(draft *cloudAgentRunDraft) error {
	system, policy, err := compileCloudAgentPoliciesForRuntime(draft.req, draft.skillSnapshots, "", cloudAgentSkillRuntimeNative)
	if err != nil {
		return err
	}
	tools, err := json.Marshal(draft.tools)
	if err != nil {
		return err
	}
	business, err := cloudAgentDraftBusinessPolicy(draft)
	if err != nil {
		return err
	}
	built, err := runlife.BuildPrompt(runlife.PromptInput{System: system, Policy: policy, Business: business, History: draft.history, Prompt: draft.req.Prompt, EpisodeID: draft.req.DramaEpisodeID, CanvasSummary: draft.canvasSummary, MemoryText: draft.contextSnapshot.Memory.Text, Tools: tools, CacheKey: cloudAgentPromptCacheKey(draft.req)})
	if err != nil {
		return err
	}
	draft.system, draft.policy = built.System, built.Policy
	draft.state = cloudAgentState{Version: 1, SkillRuntimeMode: cloudAgentSkillRuntimeNative, Request: draft.req, ParentID: draft.linkedParentID, Fingerprint: draft.fingerprint, CreativeAnchor: draft.creativeAnchor, Plan: draft.inheritedPlan, Skills: draft.skillSnapshots, Context: &draft.contextSnapshot, Capabilities: &draft.capabilities, Policy: built.Policy, Rules: built.Rules}
	cloudAgentBindDraftWorkspace(draft)
	if err := json.Unmarshal(built.Canonical, &draft.canonical); err != nil {
		return err
	}
	// Keep schema container types owned by the compiler for in-process consumers.
	draft.canonical.Tools = draft.tools
	draft.advertisedNames = built.AdvertisedNames
	return runlife.FinishPrompt(runlife.PromptFinishPorts{
		Cache: func() error {
			draft.canonical.PromptCacheKey = cloudAgentPromptCacheKeyForRequest(draft.req.CanvasID, cloudAgentPromptCacheIdentity(draft.req, draft.policy), draft.canonical.SystemPrompt, cloudAgentToolsNamed(draft.canonical.Tools, draft.advertisedNames))
			return nil
		},
		Plan: func() error { attachCloudAgentPlan(&draft.canonical, draft.inheritedPlan); return nil },
		Project: func() error {
			view := cloudAgentRuntime{Request: draft.req, SkillRuntimeMode: cloudAgentSkillRuntimeNative, RunContext: cloudAgentRunContextForDraft(cloudAgentRunContextFacts{userID: draft.userID, request: draft.req, canvasSummary: draft.canvasSummary, contextSnapshot: draft.contextSnapshot, conversation: draft.conversationFacts, override: func() *cloudAgentConversationFacts {
				if draft.scope != nil {
					return draft.scope.ConversationFacts
				}
				return nil
			}(), workspace: draft.workspace}), Memory: cloudAgentMemorySnapshot(draft.contextSnapshot.Memory)}
			var err error
			draft.canonical, err = projectCloudAgentRunContext(&view, draft.canonical)
			return err
		},
		Prewarm: func() error { return s.prepareCloudAgentRunPrewarm(draft) },
		Fingerprint: func() error {
			request, err := json.Marshal(draft.req)
			if err != nil {
				return err
			}
			snapshots, err := json.Marshal(draft.skillSnapshots)
			if err != nil {
				return err
			}
			capabilities, err := json.Marshal(draft.capabilities)
			if err != nil {
				return err
			}
			draft.resolvedFingerprint, err = runlife.ResolvedFingerprint(request, snapshots, capabilities)
			return err
		},
		Budget: func() error { return s.checkCloudAgentRunContextBudget(draft) },
	})
}
func (s *Host) checkCloudAgentRunContextBudget(draft *cloudAgentRunDraft) error {
	toolTokens, err := cloudAgentToolDirectoryCost(draft.canonical.Tools, draft.id)
	if err != nil {
		return err
	}
	content := draft.canonical
	content.Tools = nil
	content.Messages = canvasruntime.AppendReferenceContext(draft.creativeAnchor, content.Messages)
	projected, err := cloudAgentRequestEstimatedTokens(&content)
	if err != nil {
		return err
	}
	skillTokens := 0
	for _, skill := range draft.skillSnapshots {
		skillTokens += int(nativeSkillIndexContextBytes(skill))
	}
	return runlife.CheckInitialBudget(draft.id, projected, toolTokens, skillTokens, s.cloudAgentContextBudgetForRequest(draft.req).InputBudgetTokens)
}
func (s *Host) admitCloudAgentRun(draft *cloudAgentRunDraft) (*CloudAgentRun, error) {
	var run *model.CloudAgentExecution
	var task *model.Task
	var input map[string]any
	prepare := &creationTaskPreparation{}
	var runtimePolicy platform.RuntimePolicySetting
	var limits cloudAgentStepLimits
	var commit func() error
	if s.CreateCloudAgentHoldingRun != nil {
		commit = func() error {
			return s.CreateCloudAgentHoldingRun(run, task, prepare.Order, runtimePolicy, cloudAgentConversationSkillRows(run.ConversationID, draft.skillSnapshots))
		}
	}
	return runlife.Admit(runlife.AdmissionPorts[*CloudAgentRun]{
		Begin: func() error {
			var err error
			limits, err = s.cloudAgentStepLimits()
			if err != nil {
				return err
			}
			input, err = s.cloudAgentHoldingInput(draft)
			return err
		},
		NewExecution: func() error {
			state := draft.firstStepRuntime(limits)
			var err error
			run, err = s.newCloudAgentExecution(draft.userID, draft.id, draft.req.CanvasID, draft.linkedParentID, draft.conversationID, &state)
			return err
		},
		PrepareTask: func() error {
			spec := runlife.HoldingTaskFor(draft.req, billing.CreditScale)
			var err error
			task, err = s.CreateTask(draft.userID, CreateTaskRequest{ProjectID: spec.ProjectID, Type: spec.Type, Operation: spec.Operation, Prompt: draft.req.Prompt, Model: draft.req.Model, LogicalModelID: draft.req.LogicalModelID, Input: input, TraceID: draft.ids.TraceID, RequestID: draft.ids.RequestID,
				admission: &taskAdmission{ID: draft.id, AgentRunID: draft.id, MaxCharge: spec.MaxCharge, Status: model.TaskStatus(spec.Status), Stage: spec.Stage}, creationPrepare: prepare})
			return err
		},
		Protect: func() error { return s.cloudAgentProtectHoldingTask(input, task, prepare) },
		RuntimePolicy: func() (int, error) {
			var err error
			runtimePolicy, err = s.Platform().RuntimePolicy()
			return runtimePolicy.Task.ActiveTaskLimit, err
		},
		Prepared: draft.scope != nil && draft.scope.Prepared != nil,
		Stage: func() (*CloudAgentRun, error) {
			*draft.scope.Prepared = repository.CloudAgentAdmission{Execution: run, Task: task, Order: prepare.Order, Skills: cloudAgentConversationSkillRows(run.ConversationID, draft.skillSnapshots)}
			return agentRunOutput(cloudAgentRunIdentity{ID: run.ID, CanvasID: run.CanvasID, Status: run.Status, Model: draft.req.Model, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt}, draft.state)
		},
		Commit: commit, CommitUnavailable: canvasapp.ErrUnavailable,
		Read:        func() (*CloudAgentRun, error) { return s.CloudAgentRun(draft.userID, task.ID) },
		Lookup:      func() (runlife.Existing[*CloudAgentRun], error) { return s.cloudAgentDraftReplay(draft) },
		StaleRead:   func() (*CloudAgentRun, error) { return s.CloudAgentRun(draft.userID, draft.id) },
		Fingerprint: draft.fingerprint, Classify: cloudAgentClassifyStoreFailure, StaleParentMessage: repository.ErrCloudAgentStaleParent.Error(),
	})
}
func (s *Host) cloudAgentRunStoreError(draft *cloudAgentRunDraft, runtimePolicy platform.RuntimePolicySetting, err error) (*CloudAgentRun, error) {
	return runlife.ResolveStoreFailure(runlife.StoreFailurePorts[*CloudAgentRun]{Lookup: func() (runlife.Existing[*CloudAgentRun], error) { return s.cloudAgentDraftReplay(draft) }, StaleRead: func() (*CloudAgentRun, error) { return s.CloudAgentRun(draft.userID, draft.id) }, Fingerprint: draft.fingerprint, Classify: cloudAgentClassifyStoreFailure, ActiveTaskLimit: runtimePolicy.Task.ActiveTaskLimit, StaleParentMessage: repository.ErrCloudAgentStaleParent.Error()}, err)
}
func (draft *cloudAgentRunDraft) firstStepRuntime(stepLimits cloudAgentStepLimits) cloudAgentRuntime {
	req := draft.req
	var workspace *WorkspaceSnapshot
	if agentBusinessScope(req).Type == "canvas" {
		workspace = &draft.workspace
	}
	contract := agentruntime.NewFirstStepContract(draft.id)
	return cloudAgentRuntime{
		Context:           &draft.contextSnapshot,
		Capabilities:      &draft.capabilities,
		ToolSchemaVersion: cloudAgentToolSchemaVersion,
		Workspace:         workspace,
		RunContext: cloudAgentRunContextForDraft(cloudAgentRunContextFacts{userID: draft.userID, request: draft.req, canvasSummary: draft.canvasSummary, contextSnapshot: draft.contextSnapshot, conversation: draft.conversationFacts, override: func() *cloudAgentConversationFacts {
			if draft.scope != nil {
				return draft.scope.ConversationFacts
			}
			return nil
		}(), workspace: draft.workspace}),
		Rules:        draft.state.Rules,
		RuntimeRunID: draft.id, RuntimeTraceID: draft.ids.TraceID, RuntimeRequestID: draft.ids.RequestID,
		Request: req, Policy: draft.policy, ParentID: draft.linkedParentID, Fingerprint: draft.fingerprint,
		SkillRuntimeMode: cloudAgentSkillRuntimeNative, CreativeAnchor: draft.creativeAnchor, TextHistory: draft.history, Skills: draft.skillSnapshots,
		Canonical: draft.canonical, Decisions: map[string]string{}, Events: []cloudAgentEvent{},
		ToolReadResults: draft.prewarmCache, CanvasRead: draft.prewarmLedger, ResolvedFingerprint: draft.resolvedFingerprint,
		ServerSnapshotHashes: draft.prewarmSnapshotHashes,
		Plan:                 draft.inheritedPlan, StepLimits: stepLimits, CallLimits: stepLimits.CallLimits,
		VisionRequestTail:   draft.canvas != nil,
		TokenAnchor:         draft.inheritedUsage,
		DisclosureVersion:   cloudAgentToolDisclosureVersion,
		AdvertisedToolNames: draft.advertisedNames,
		ContractVersion:     contract.ContractVersion, Phase: contract.Phase,
		Snapshot: cloudAgentContractSnapshotFor(draft.canonical.SystemPrompt, draft.canonical.Tools), PlaceholderTaskID: contract.PlaceholderTaskID,
	}
}

func (s *Host) isolatedAgentSkillSelection(draft *cloudAgentRunDraft) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.Isolated(draft.userID, draft.conversationID, draft.parentID, sessionSkillDefinition(draft.definition), draft.req)
}
func sessionSkillDefinition(definition AgentDefinition) sessionskill.Definition {
	return sessionskill.Definition{BusinessType: definition.BusinessType, DefaultSkillScopes: definition.DefaultSkillScopes, SkillIDs: definition.SkillIDs, AllowUserSkills: definition.AllowUserSkills}
}
func validateCloudAgentSkillMount(previous []cloudAgentSkill, request CloudAgentRequest) error {
	projected := make([]sessionskill.Snapshot, 0, len(previous))
	for _, item := range previous {
		projected = append(projected, sessionskill.Snapshot{ID: item.ID, Source: item.Source})
	}
	return sessionskill.ValidateMount(projected, request.SkillIDs, request.SkillMountChange)
}
func (s *Host) validateCloudAgentDraftSkillMount(draft *cloudAgentRunDraft, parent *model.CloudAgentExecution, state cloudAgentRuntime) error {
	current, err := sessionPresetSnapshots(state.Skills)
	if err != nil {
		return err
	}
	originID := ""
	if draft.scope != nil {
		originID = draft.scope.SkillMountParentID
	}
	return sessionskill.ValidateDraftMount(sessionskill.MountPorts{Read: func(userID, id string) (sessionskill.MountOrigin, error) {
		row, err := s.repo.CloudAgent(userID, id)
		if err != nil {
			return sessionskill.MountOrigin{}, err
		}
		value, err := cloudAgentDecode(row)
		if err != nil {
			return sessionskill.MountOrigin{}, err
		}
		skills, err := sessionPresetSnapshots(value.Skills)
		return sessionskill.MountOrigin{Run: row, Skills: skills}, err
	}}, draft.userID, originID, parent, current, draft.req)
}
func (s *Host) agentDefinitionDefaultSkills(definition AgentDefinition) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.Defaults(sessionskill.Definition{BusinessType: definition.BusinessType, DefaultSkillScopes: definition.DefaultSkillScopes, SkillIDs: definition.SkillIDs, AllowUserSkills: definition.AllowUserSkills})
}
func (s *Host) cloudAgentConversationIDFor(userID, runID, parentID string) string {
	if parentID == "" {
		return runID
	}
	if parent, err := s.repo.CloudAgent(userID, parentID); err == nil {
		return kernel.FirstNonEmpty(parent.ConversationID, parentID)
	}
	return parentID
}
func agentSkillConversationRow(conversationID string, item skills.SkillSelectionItem, position int) model.AgentConversationSkill {
	return model.AgentConversationSkill{
		ConversationID: conversationID,
		SkillID:        item.SkillID,
		SkillVersionID: item.VersionID,
		ContentHash:    item.ContentHash,
		Source:         item.Source,
		Position:       position,
	}
}
func (s *Host) resolveRunSkills(userID, conversationID string, ids []string, newConversation bool) ([]cloudAgentSkill, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	frozen, err := s.AgentSessionSkills.Resolve(userID, conversationID, ids, newConversation)
	if err != nil {
		return nil, err
	}
	return cloudAgentSkillsFromSession(frozen)
}
func cloudAgentSkillsFromSession(frozen []sessionskill.Snapshot) ([]cloudAgentSkill, error) {
	raw, err := json.Marshal(frozen)
	if err != nil {
		return nil, err
	}
	var result []cloudAgentSkill
	err = json.Unmarshal(raw, &result)
	return result, err
}
func (s *Host) newConversationSkillSelection(userID string, ids []string) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.NewSelection(userID, ids)
}

// The following adapters only bind domain owners and codec the single draft.
func cloudAgentDraftBusinessPolicy(draft *cloudAgentRunDraft) (promptcontract.BusinessPolicy, error) {
	switch agentBusinessScope(draft.req).Type {
	case "canvas":
		return canvas.AgentPromptPolicy(draft.workspace.Revision, draft.workspace.AgentsMD), nil
	case "drama":
		return drama.AgentPromptPolicy(agentProfilePromptsEnabled()), nil
	case AgentPlatformBusinessType:
		return platform.AgentPromptPolicy(agentProfilePromptsEnabled()), nil
	default:
		return promptcontract.BusinessPolicy{}, nil
	}
}
func cloudAgentBindDraftWorkspace(draft *cloudAgentRunDraft) {
	if agentBusinessScope(draft.req).Type == "canvas" {
		draft.state.Workspace = &draft.workspace
	}
}
func (s *Host) cloudAgentDraftReplay(draft *cloudAgentRunDraft) (runlife.Existing[*CloudAgentRun], error) {
	ref, err := s.cloudAgentRunRefFor(draft.userID, draft.id)
	if err != nil {
		return runlife.Existing[*CloudAgentRun]{}, err
	}
	return runlife.Existing[*CloudAgentRun]{Fingerprint: ref.State.Fingerprint, Read: func() (*CloudAgentRun, error) { return s.CloudAgentRun(draft.userID, ref.Identity.ID) }}, nil
}
func cloudAgentClassifyStoreFailure(err error) runlife.StoreFailure {
	return runlife.ClassifyStoreFailure(err, runlife.StoreErrors{QuestionPending: repository.ErrAgentMessageQuestionPending, StaleParent: repository.ErrCloudAgentStaleParent, Conflict: repository.ErrCreationConflict, ActiveLimit: repository.ErrActiveTaskLimit, Credits: repository.ErrInsufficientCredits, ModelUnavailable: repository.ErrLogicalModelUnavailable})
}
func (s *Host) cloudAgentHoldingInput(draft *cloudAgentRunDraft) (map[string]any, error) {
	history, err := json.Marshal(draft.history)
	if err != nil {
		return nil, err
	}
	state, err := json.Marshal(draft.state)
	if err != nil {
		return nil, err
	}
	canonical, err := json.Marshal(draft.canonical)
	if err != nil {
		return nil, err
	}
	raw, err := runlife.EncodeHoldingInput(runlife.HoldingInput{Request: draft.req, History: history, State: state, Canonical: canonical, System: draft.system, Reasoning: draft.policy.ReasoningMode, OutputTokens: s.cloudAgentContextBudgetForRequest(draft.req).MaxOutputTokens})
	if err != nil {
		return nil, err
	}
	var input map[string]any
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, err
	}
	// Preserve the original in-process checkpoint containers for secret protection.
	input["textHistory"], input["cloudAgent"] = draft.history, draft.state
	input["agentRequests"] = map[string]any{"canonical": draft.canonical}
	return input, nil
}
func (s *Host) cloudAgentProtectHoldingTask(input map[string]any, task *model.Task, prepare *creationTaskPreparation) error {
	if err := s.SettingsSecrets.ProtectTaskSecrets(input); err != nil {
		return err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	task.InputJSON = string(raw)
	if prepare.Order != nil {
		task.BillingOrderID = prepare.Order.ID
	}
	return nil
}

func cloudAgentPublicBusinessScope(scope agentruntime.BusinessScope) agentruntime.BusinessScope {
	return platform.PublicAgentBusinessScope(scope)
}
