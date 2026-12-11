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
	runliestore "yingce/backend/internal/agent/runlife/store"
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

// cloudAgentRunCreation is the request-scoped creation wiring. Identity,
// parent sequencing, freeze order, prompt assembly and admission policy live in
// runlife; domain snapshots and persistence stay with their owners. The struct
// itself is composition, not a second run owner.
type cloudAgentRunCreation struct {
	service     *Host
	draft       *cloudAgentRunDraft
	reader      runliestore.CreationReader[cloudAgentRuntime]
	parentState cloudAgentRuntime
}

func (s *Host) createCloudAgentRunScoped(ctx context.Context, userID string, req CloudAgentRequest, parentID string, scope *cloudAgentRunScope) (*CloudAgentRun, error) {
	if s == nil {
		return nil, runlife.ErrUnavailable
	}
	draft := &cloudAgentRunDraft{userID: userID, parentID: parentID, scope: scope, req: req, ids: correlation.IDsFrom(ctx)}
	creation := cloudAgentRunCreation{service: s, draft: draft, reader: runliestore.CreationReader[cloudAgentRuntime]{Repo: s.repo, Decode: cloudAgentDecode}}
	return creation.create()
}
func (c cloudAgentRunCreation) create() (*CloudAgentRun, error) {
	return runlife.Create(c.draft, runlife.Creation[*cloudAgentRunDraft, *CloudAgentRun]{
		Check: func(*cloudAgentRunDraft) error { return c.service.checkCloudAgentRunRequest(c.draft) },
		PrewarmBeforeIdentity: func(*cloudAgentRunDraft) error {
			return c.service.cloudAgentPrewarmBeforeFingerprint(c.draft)
		},
		Identify: func(*cloudAgentRunDraft) error { return c.identify() },
		Lookup:   func(*cloudAgentRunDraft) (runlife.Existing[*CloudAgentRun], error) { return c.replay() },
		Missing: func(err error) bool {
			var appErr *kernel.AppError
			return errors.As(err, &appErr) && appErr.Status == 404
		},
		Fingerprint:         func(*cloudAgentRunDraft) string { return c.draft.fingerprint },
		AdmitSDK:            func(*cloudAgentRunDraft) error { return agentSDKAdmissionEnabled(c.draft.req) },
		HasParent:           func(*cloudAgentRunDraft) bool { return c.draft.parentID != "" },
		Inherit:             func(*cloudAgentRunDraft) error { return c.inherit() },
		Freeze:              func(*cloudAgentRunDraft) error { return c.freezeInputs() },
		Prompt:              func(*cloudAgentRunDraft) error { return c.buildPrompt() },
		Admit:               func(*cloudAgentRunDraft) (*CloudAgentRun, error) { return c.admit() },
		IdempotencyConflict: agentIdempotencyConflict,
	})
}
func (c cloudAgentRunCreation) identify() error {
	facts := runlife.IdentityFacts{UserID: c.draft.userID, ParentID: c.draft.parentID, IdempotencyKey: c.draft.req.IdempotencyKey}
	if c.draft.scope != nil && c.draft.scope.ConversationID != "" {
		facts.HasScope = true
		facts.ScopeConversationID, facts.ScopeParentID = c.draft.scope.ConversationID, c.draft.scope.ParentID
	}
	identity, err := runlife.IdentifyRun(facts, c.draft.req, runlife.IdentityPorts{ParentConversation: c.reader.ConversationID})
	if err != nil {
		return err
	}
	c.draft.id, c.draft.conversationID = identity.ID, identity.ConversationID
	c.draft.linkedParentID, c.draft.fingerprint = identity.LinkedParentID, identity.Fingerprint
	return nil
}
func (c cloudAgentRunCreation) inherit() error {
	userID, parentID := c.draft.userID, c.draft.parentID
	parentRef, err := c.service.cloudAgentRunRefFor(userID, parentID)
	if err != nil {
		return err
	}
	var parentRun *CloudAgentRun
	return runlife.InheritParent(runlife.ParentPorts{
		Validate: func() error {
			return runlife.ValidateParent(runlife.ParentFacts{
				SameScope:      agentBusinessScope(parentRef.State.Request) == agentBusinessScope(c.draft.req),
				SameDefinition: !cloudAgentParentDefinitionMismatch(parentRef.State.Capabilities, c.draft.definition.ID),
				Status:         parentRef.Identity.Status,
				RequireContext: func() error {
					return agentRequireIsolatedContext(parentRef.State.Context, userID, agentBusinessScope(c.draft.req))
				},
			})
		},
		Superseded: func() bool { return c.service.cloudAgentParentCanBeSuperseded(userID, parentID) },
		Run: func() (runlife.ParentRunFacts, error) {
			parentRun, err = c.service.CloudAgentRun(userID, parentID, CloudAgentRunViewOptions{EventLimit: cloudAgentContinuationEventLimit})
			if err != nil {
				return runlife.ParentRunFacts{}, err
			}
			return runlife.ParentRunFacts{Status: parentRun.Status, CleanupPending: parentRun.CleanupPending}, nil
		},
		Archive:   func() error { return c.archiveSupersededParent(userID, parentID, parentRun) },
		Execution: func() (*model.CloudAgentExecution, error) { return c.reader.Row(userID, parentID) },
		Decode: func(execution *model.CloudAgentExecution) error {
			state, decodeErr := c.reader.State(execution)
			if decodeErr != nil {
				return decodeErr
			}
			c.parentState = state
			if state.RunContext != nil {
				c.draft.conversationFacts = state.RunContext.Conversation
			}
			return nil
		},
		Mount:   func(execution *model.CloudAgentExecution) error { return c.validateSkillMount(execution) },
		Inherit: func() error { return c.inheritState() },
		History: func() error { return c.inheritHistory(parentRef, parentRun) },
	})
}
func (c cloudAgentRunCreation) archiveSupersededParent(userID, parentID string, parentRun *CloudAgentRun) error {
	execution, err := c.reader.Row(userID, parentID)
	if err != nil {
		return err
	}
	archived, err := runlife.ArchiveSupersededParent(execution, cloudAgentRunTerminal(execution.Status), func() error {
		return c.service.terminateCloudAgent(execution, runlife.SupersededParentMessage)
	})
	if err != nil {
		return err
	}
	if archived {
		parentRun.Status = "failed"
	}
	log.Printf("agent run %s cannot resume after a contract change; archived and continuing in a new turn", parentID)
	return nil
}
func (c cloudAgentRunCreation) validateSkillMount(execution *model.CloudAgentExecution) error {
	current, err := sessionPresetSnapshots(c.parentState.Skills)
	if err != nil {
		return err
	}
	originID := ""
	if c.draft.scope != nil {
		originID = c.draft.scope.SkillMountParentID
	}
	return sessionskill.ValidateDraftMount(sessionskill.MountPorts{Read: func(userID, id string) (sessionskill.MountOrigin, error) {
		run, err := c.reader.Row(userID, id)
		if err != nil {
			return sessionskill.MountOrigin{}, err
		}
		state, err := c.reader.State(run)
		if err != nil {
			return sessionskill.MountOrigin{}, err
		}
		skills, err := sessionPresetSnapshots(state.Skills)
		return sessionskill.MountOrigin{Run: run, Skills: skills}, err
	}}, c.draft.userID, originID, execution, current, c.draft.req)
}
func (c cloudAgentRunCreation) inheritState() error {
	c.draft.creativeAnchor = c.parentState.CreativeAnchor
	c.draft.inheritedPlan = c.parentState.Plan
	c.draft.inheritedUsage = cloudAgentInheritedTokenAnchor(&c.parentState, c.draft.req)
	return nil
}
func (c cloudAgentRunCreation) inheritHistory(parentRef *cloudAgentRunRef, parentRun *CloudAgentRun) error {
	parentPrompt := c.parentState.Request.Prompt
	if parentRef.LegacyTask != nil && strings.TrimSpace(parentRef.LegacyTask.Prompt) != "" {
		parentPrompt = parentRef.LegacyTask.Prompt
	}
	history := c.parentState.TextHistory
	if history == nil {
		history = cloudAgentLegacyHistory(c.parentState.Canonical.Messages, parentPrompt)
	}
	text, context, err := cloudAgentContinuationReply(parentRef.LegacyTask, parentRun)
	if err != nil {
		return err
	}
	history = cloudAgentContinuationHistory(history, c.parentState, parentPrompt, text)
	if strings.TrimSpace(context) != "" {
		history = append(history, providerTextMessage{Role: "user", Content: context, AgentContextSource: "continuation"})
	}
	c.draft.history = history
	return nil
}
func (c cloudAgentRunCreation) freezeInputs() error {
	draft := c.draft
	return runlife.FreezeInputs(runlife.FreezePorts{
		History: draft.history, SetHistory: func(history []generation.TextMessage) { draft.history = history },
		FreezeAnchor: func() error {
			var err error
			draft.creativeAnchor, err = canvasruntime.FreezeRunAnchor(c.service.repo, draft.userID, draft.canvas, draft.req.Prompt, draft.creativeAnchor, readprojection.Default())
			return err
		},
		Features: func() error {
			draft.req.VisionEnabled = c.service.cloudAgentVisionEnabled(draft.req)
			draft.req.ShortplayEnabled = c.service.cloudAgentShortplayCanvas(draft.userID, draft.canvas)
			return nil
		},
		Workspace: func() error { return c.freezeWorkspace() },
		Preset: func() error {
			var scopeSnapshots []cloudAgentSkill
			if draft.scope != nil {
				scopeSnapshots = draft.scope.PresetLookupSnapshots
			}
			snapshots, tools, err := c.service.cloudAgentPresetFreeze(cloudAgentPresetFreezeFacts{userID: draft.userID, parentID: draft.parentID, request: draft.req, skillSnapshots: draft.skillSnapshots, scopeSnapshots: scopeSnapshots, businessTools: draft.definition.BusinessTools})
			if err != nil {
				return err
			}
			draft.skillSnapshots = snapshots
			draft.definition.BusinessTools = tools
			return nil
		},
		ValidatePrewarm: func() error { return validateCloudAgentPrewarmProgram(string(draft.req.Prewarm)) },
		Context: func() error {
			context, err := c.service.LoadAgentContextSnapshot(AgentContextScope{UserID: draft.userID, Business: agentBusinessScope(draft.req)}, AgentContextPolicy{MemoryPolicy: draft.definition.MemoryPolicy})
			draft.contextSnapshot = context
			if err != nil {
				return err
			}
			draft.req.MemoryMode = context.Memory.Mode
			return nil
		},
		Search: func() error {
			enabled, err := c.service.agentWebSearchEnabled()
			draft.req.WebSearchEnabled = enabled
			return err
		},
		Directory: func() error {
			var err error
			draft.capabilities, draft.tools, err = compileAgentRunCapabilityDirectory(draft.definition, draft.req, len(draft.skillSnapshots) > 0)
			return err
		},
		AdmitPrewarm: func() error { return c.service.cloudAgentPrewarmAdmit(draft) },
		ModelTools:   func() error { return c.service.checkAgentModelToolSupport(draft.req, draft.id) },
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
			draft.canvasSummary, err = canvasruntime.FreezeRunSummary(c.service.repo, draft.canvas, draft.req.ContextScope, draft.req.FocusNodeIDs)
			return err
		},
	})
}

func (c cloudAgentRunCreation) freezeWorkspace() error {
	draft := c.draft
	var selected []skills.SkillSelectionItem
	return runlife.FreezeWorkspace(runlife.WorkspaceFreezePorts{
		HasPrepared: draft.scope != nil && draft.scope.Workspace != nil, RequireWorkspace: agentBusinessScope(draft.req).Type == "canvas",
		Reuse: func() error {
			draft.workspace, draft.skillSnapshots = *draft.scope.Workspace, draft.scope.Skills
			return nil
		},
		FreezeWorkspace: func() error {
			var err error
			draft.workspace, err = c.service.FreezeWorkspaceSnapshot(draft.userID, draft.req.CanvasID)
			return err
		},
		SelectSkills: func() error { var err error; selected, err = c.skillSelection(); return err },
		FreezeSkills: func() error {
			var err error
			draft.skillSnapshots, err = c.service.freezeRunSkillSnapshots(draft.userID, selected)
			return err
		},
	})
}
func (c cloudAgentRunCreation) skillSelection() ([]skills.SkillSelectionItem, error) {
	if c.service == nil || c.service.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return c.service.AgentSessionSkills.Isolated(c.draft.userID, c.draft.conversationID, c.draft.parentID, sessionSkillDefinition(c.draft.definition), c.draft.req)
}

func (c cloudAgentRunCreation) buildPrompt() error {
	draft := c.draft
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
		Prewarm: func() error { return c.service.prepareCloudAgentRunPrewarm(draft) },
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
		Budget: func() error { return c.checkBudget() },
	})
}

func (c cloudAgentRunCreation) checkBudget() error {
	draft := c.draft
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
	return runlife.CheckInitialBudget(draft.id, projected, toolTokens, skillTokens, c.service.cloudAgentContextBudgetForRequest(draft.req).InputBudgetTokens)
}

func (c cloudAgentRunCreation) admit() (*CloudAgentRun, error) {
	draft := c.draft
	var run *model.CloudAgentExecution
	var task *model.Task
	var input map[string]any
	prepare := &creationTaskPreparation{}
	var runtimePolicy platform.RuntimePolicySetting
	var limits cloudAgentStepLimits
	var commit func() error
	if c.service.CreateCloudAgentHoldingRun != nil {
		commit = func() error {
			return c.service.CreateCloudAgentHoldingRun(run, task, prepare.Order, runtimePolicy, cloudAgentConversationSkillRows(run.ConversationID, draft.skillSnapshots))
		}
	}
	return runlife.Admit(runlife.AdmissionPorts[*CloudAgentRun]{
		Begin: func() error {
			var err error
			limits, err = c.service.cloudAgentStepLimits()
			if err != nil {
				return err
			}
			input, err = c.holdingInput()
			return err
		},
		NewExecution: func() error {
			state := draft.firstStepRuntime(limits)
			var err error
			run, err = c.service.newCloudAgentExecution(draft.userID, draft.id, draft.req.CanvasID, draft.linkedParentID, draft.conversationID, &state)
			return err
		},
		PrepareTask: func() error {
			spec := runlife.HoldingTaskFor(draft.req, billing.CreditScale)
			var err error
			task, err = c.service.CreateTask(draft.userID, CreateTaskRequest{ProjectID: spec.ProjectID, Type: spec.Type, Operation: spec.Operation, Prompt: draft.req.Prompt, Model: draft.req.Model, LogicalModelID: draft.req.LogicalModelID, Input: input, TraceID: draft.ids.TraceID, RequestID: draft.ids.RequestID,
				admission: &taskAdmission{ID: draft.id, AgentRunID: draft.id, MaxCharge: spec.MaxCharge, Status: model.TaskStatus(spec.Status), Stage: spec.Stage}, creationPrepare: prepare})
			return err
		},
		Protect: func() error { return c.protectHoldingTask(input, task, prepare) },
		RuntimePolicy: func() (int, error) {
			var err error
			runtimePolicy, err = c.service.Platform().RuntimePolicy()
			return runtimePolicy.Task.ActiveTaskLimit, err
		},
		Prepared: draft.scope != nil && draft.scope.Prepared != nil,
		Stage: func() (*CloudAgentRun, error) {
			*draft.scope.Prepared = repository.CloudAgentAdmission{Execution: run, Task: task, Order: prepare.Order, Skills: cloudAgentConversationSkillRows(run.ConversationID, draft.skillSnapshots)}
			return agentRunOutput(cloudAgentRunIdentity{ID: run.ID, CanvasID: run.CanvasID, Status: run.Status, Model: draft.req.Model, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt}, draft.state)
		},
		Commit: commit, CommitUnavailable: canvasapp.ErrUnavailable,
		Read:        func() (*CloudAgentRun, error) { return c.service.CloudAgentRun(draft.userID, task.ID) },
		Lookup:      func() (runlife.Existing[*CloudAgentRun], error) { return c.replay() },
		StaleRead:   func() (*CloudAgentRun, error) { return c.service.CloudAgentRun(draft.userID, draft.id) },
		Fingerprint: draft.fingerprint, Classify: cloudAgentClassifyStoreFailure, StaleParentMessage: repository.ErrCloudAgentStaleParent.Error(),
	})
}

func (c cloudAgentRunCreation) replay() (runlife.Existing[*CloudAgentRun], error) {
	ref, err := c.service.cloudAgentRunRefFor(c.draft.userID, c.draft.id)
	if err != nil {
		return runlife.Existing[*CloudAgentRun]{}, err
	}
	return runlife.Existing[*CloudAgentRun]{Fingerprint: ref.State.Fingerprint, Read: func() (*CloudAgentRun, error) { return c.service.CloudAgentRun(c.draft.userID, ref.Identity.ID) }}, nil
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

// The shared message/skill paths still consume these narrow entrypoints. They
// keep their signature while the creation policy lives in runlife.
func sessionSkillDefinition(definition AgentDefinition) sessionskill.Definition {
	return sessionskill.Definition{BusinessType: definition.BusinessType, DefaultSkillScopes: definition.DefaultSkillScopes, SkillIDs: definition.SkillIDs, AllowUserSkills: definition.AllowUserSkills}
}
func (s *Host) agentDefinitionDefaultSkills(definition AgentDefinition) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.Defaults(sessionSkillDefinition(definition))
}
func agentSkillConversationRow(conversationID string, item skills.SkillSelectionItem, position int) model.AgentConversationSkill {
	return model.AgentConversationSkill{ConversationID: conversationID, SkillID: item.SkillID, SkillVersionID: item.VersionID, ContentHash: item.ContentHash, Source: item.Source, Position: position}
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
func cloudAgentClassifyStoreFailure(err error) runlife.StoreFailure {
	return runlife.ClassifyStoreFailure(err, runlife.StoreErrors{QuestionPending: repository.ErrAgentMessageQuestionPending, StaleParent: repository.ErrCloudAgentStaleParent, Conflict: repository.ErrCreationConflict, ActiveLimit: repository.ErrActiveTaskLimit, Credits: repository.ErrInsufficientCredits, ModelUnavailable: repository.ErrLogicalModelUnavailable})
}
func (c cloudAgentRunCreation) holdingInput() (map[string]any, error) {
	draft := c.draft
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
	raw, err := runlife.EncodeHoldingInput(runlife.HoldingInput{Request: draft.req, History: history, State: state, Canonical: canonical, System: draft.system, Reasoning: draft.policy.ReasoningMode, OutputTokens: c.service.cloudAgentContextBudgetForRequest(draft.req).MaxOutputTokens})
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
func (c cloudAgentRunCreation) protectHoldingTask(input map[string]any, task *model.Task, prepare *creationTaskPreparation) error {
	if err := c.service.SettingsSecrets.ProtectTaskSecrets(input); err != nil {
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
