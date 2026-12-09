package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/billing"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/correlation"
	cpapp "yingce/backend/internal/creationplatform/application"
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

func (s *Service) createCloudAgentRunScoped(ctx context.Context, userID string, req CloudAgentRequest, parentID string, scope *cloudAgentRunScope) (run *CloudAgentRun, err error) {
	stage := "check"
	defer func() {
		var appErr *kernel.AppError
		if err != nil && !errors.As(err, &appErr) {
			err = fmt.Errorf("create agent run stage=%s: %w", stage, err)
		}
	}()
	draft := &cloudAgentRunDraft{userID: userID, parentID: parentID, scope: scope, req: req, ids: correlation.IDsFrom(ctx)}
	if err := s.checkCloudAgentRunRequest(draft); err != nil {
		return nil, err
	}
	if err := s.cloudAgentPrewarmBeforeFingerprint(draft); err != nil {
		return nil, err
	}
	draft.id = cloudAgentID(userID, draft.req.IdempotencyKey)
	draft.conversationID = s.cloudAgentConversationIDFor(userID, draft.id, parentID)
	draft.linkedParentID = parentID
	if scope != nil && scope.ConversationID != "" {
		draft.conversationID = scope.ConversationID
		draft.linkedParentID = scope.ParentID
	}
	draft.fingerprint = cloudAgentFingerprint(draft.req, parentID)
	if ref, lookupErr := s.cloudAgentRunRefFor(userID, draft.id); lookupErr == nil {
		if ref.State.Fingerprint == "" || ref.State.Fingerprint != draft.fingerprint {
			return nil, agentIdempotencyConflict("幂等键已用于不同请求，请使用新的幂等键")
		}
		return s.CloudAgentRun(userID, ref.Identity.ID)
	} else {
		var appErr *kernel.AppError
		if !errors.As(lookupErr, &appErr) || appErr.Status != 404 {
			return nil, lookupErr
		}
	}
	if err := agentSDKAdmissionEnabled(draft.req); err != nil {
		return nil, err
	}
	stage = "inherit"
	if parentID != "" {
		if err := s.inheritCloudAgentParent(draft); err != nil {
			return nil, err
		}
	}
	stage = "freeze_inputs"
	if err := s.freezeCloudAgentRunInputs(draft); err != nil {
		return nil, err
	}
	stage = "build_prompt"
	if err := s.buildCloudAgentRunPrompt(draft); err != nil {
		return nil, err
	}
	stage = "admit"
	return s.admitCloudAgentRun(draft)
}
func (s *Service) inheritCloudAgentParent(draft *cloudAgentRunDraft) error {
	userID, parentID := draft.userID, draft.parentID
	parentRef, parentErr := s.cloudAgentRunRefFor(userID, parentID)
	if parentErr != nil {
		return parentErr
	}
	if agentBusinessScope(parentRef.State.Request) != agentBusinessScope(draft.req) {
		return kernel.Forbidden("不能跨业务对象追加 Agent 消息")
	}
	if err := agentRequireIsolatedContext(parentRef.State.Context, userID, agentBusinessScope(draft.req)); err != nil {
		return err
	}
	if cloudAgentParentDefinitionMismatch(parentRef.State.Capabilities, draft.definition.ID) {
		return kernel.Forbidden("不能更换同一 Agent 会话的配置身份")
	}
	if parentRef.Identity.Status == "queued" || parentRef.Identity.Status == "running" {
		return kernel.NewAppError(409, "上一轮仍在执行，请等待结束")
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
	} else if !cloudAgentRunTerminal(parentRun.Status) || parentRun.CleanupPending {
		return kernel.NewAppError(409, "上一轮 Agent 尚未结束")
	}
	parentExecution, err := s.repo.CloudAgent(userID, parentID)
	if err != nil {
		return err
	}
	parentState, err := cloudAgentDecode(parentExecution)
	if err != nil {
		return kernel.WrapAppError(409, "上一轮 Agent 历史记录不完整，无法继续对话；请新建对话", err)
	}
	inheritCloudAgentConversationFacts(draft, &parentState)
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
func (s *Service) archiveSupersededCloudAgentParent(userID, parentID string, parentRun *CloudAgentRun) error {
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
func (s *Service) freezeCloudAgentRunInputs(draft *cloudAgentRunDraft) error {
	draft.history = trimCloudAgentTextHistory(draft.history, cloudAgentHistoryKeepRounds, cloudAgentHistoryMaxBytes)
	encodedHistory, err := json.Marshal(draft.history)
	if err != nil {
		return err
	}
	if len(encodedHistory) > 192<<10 {
		return kernel.BadAuthRequest("对话上下文超过 192KB 安全上限，请新建对话")
	}
	var inheritedAnchor *cloudAgentCreativeAnchor
	if draft.creativeAnchor.Version > 0 {
		inheritedAnchor = &draft.creativeAnchor
	}
	if draft.canvas != nil {
		draft.creativeAnchor, err = cloudAgentCreativeAnchorForCanvas(s.repo, draft.userID, draft.canvas, draft.req.Prompt, inheritedAnchor)
		if err != nil {
			return fmt.Errorf("freeze anchor: %w", err)
		}
	}
	draft.req.VisionEnabled = s.cloudAgentVisionEnabled(draft.req)
	draft.req.ShortplayEnabled = s.cloudAgentShortplayCanvas(draft.userID, draft.canvas)
	if err := s.freezeCloudAgentRunWorkspace(draft); err != nil {
		return err
	}
	if err := s.cloudAgentPresetFreeze(draft); err != nil {
		return err
	}
	if err := validateCloudAgentPrewarmProgram(string(draft.req.Prewarm)); err != nil {
		return err
	}
	contextScope := AgentContextScope{UserID: draft.userID, Business: agentBusinessScope(draft.req)}
	contextPolicy := AgentContextPolicy{MemoryPolicy: draft.definition.MemoryPolicy}
	draft.contextSnapshot, err = s.LoadAgentContextSnapshot(contextScope, contextPolicy)
	if err != nil {
		return fmt.Errorf("freeze context snapshot: %w", err)
	}
	draft.req.MemoryMode = draft.contextSnapshot.Memory.Mode
	draft.req.WebSearchEnabled, err = s.agentWebSearchEnabled()
	if err != nil {
		return err
	}
	draft.capabilities, draft.tools, err = compileAgentRunCapabilityDirectory(draft.definition, draft.req, len(draft.skillSnapshots) > 0)
	if err != nil {
		return err
	}
	if err := s.cloudAgentPrewarmAdmit(draft); err != nil {
		return err
	}
	if err := s.checkAgentModelToolSupport(draft.req, draft.id); err != nil {
		return fmt.Errorf("freeze model tools: %w", err)
	}
	draft.capabilities.DirectoryVersion = agentCapabilityDirectoryVersion
	draft.capabilities.DirectoryHash, err = agentCapabilityDirectoryHash(draft.capabilities, draft.tools)
	if err != nil {
		return agentCapabilityConfigurationError("无法冻结工具目录", "")
	}
	if len(draft.req.ContextScope) != 0 {
		draft.canvasSummary, err = cloudAgentCanvasSummaryForRepo(s.repo, draft.canvas, draft.req.FocusNodeIDs...)
		if err != nil {
			return err
		}
	}
	return nil
}
func (s *Service) freezeCloudAgentRunWorkspace(draft *cloudAgentRunDraft) error {
	scope := draft.scope
	if scope != nil && scope.Workspace != nil {
		draft.workspace, draft.skillSnapshots = *scope.Workspace, scope.Skills
		return nil
	}
	var err error
	if agentBusinessScope(draft.req).Type == "canvas" {
		draft.workspace, err = s.FreezeWorkspaceSnapshot(draft.userID, draft.req.CanvasID)
		if err != nil {
			return fmt.Errorf("workspace snapshot: %w", err)
		}
	}
	selected, err := s.isolatedAgentSkillSelection(draft)
	if err != nil {
		return fmt.Errorf("skill selection: %w", err)
	}
	draft.skillSnapshots, err = s.freezeRunSkillSnapshots(draft.userID, selected)
	if err != nil {
		return fmt.Errorf("skill snapshots: %w", err)
	}
	return nil
}
func (s *Service) buildCloudAgentRunPrompt(draft *cloudAgentRunDraft) error {
	req := draft.req
	system, policy, err := compileCloudAgentPoliciesForRuntime(req, draft.skillSnapshots, "", cloudAgentSkillRuntimeNative)
	if err != nil {
		return err
	}
	preferences := agentSharedPreferencesPrompt(draft.contextSnapshot.Preferences)
	_ = preferences // 用户偏好属于用户指令层，由 projectCloudAgentRunContext 投影，不再拼进 system。
	businessType := agentBusinessScope(req).Type
	if businessType == "canvas" {
		system += "\n每步最多提交一个写工具调用（可包含多项操作）。等待回执后再写；写入依据过期时重新读取目标字段。\n"
	}
	draft.system, draft.policy = system, policy
	draft.state = cloudAgentState{Version: 1, SkillRuntimeMode: cloudAgentSkillRuntimeNative, Request: req, ParentID: draft.linkedParentID, Fingerprint: draft.fingerprint, CreativeAnchor: draft.creativeAnchor, Plan: draft.inheritedPlan, Skills: draft.skillSnapshots, Context: &draft.contextSnapshot, Capabilities: &draft.capabilities, Policy: policy}
	if businessType == "canvas" {
		draft.state.Workspace = &draft.workspace
		draft.state.Rules = append(draft.state.Rules, AgentRuleSnapshot{Source: "canvas", Revision: draft.workspace.Revision, Text: draft.workspace.AgentsMD})
	} else if businessType == "drama" {
		if !agentProfilePromptsEnabled() {
			businessPolicy := "\n本轮是短剧项目的只读顾问。使用 drama_read_episode（episodeId 为本项目分集 ID）读取分集剧情与镜头。输出均为待用户采用的提议；不能宣称已修改剧本、已提交生成或已采用。现有短剧后端调度器是作业与采用的唯一权威。\n"
			system += businessPolicy
			draft.state.Rules = []AgentRuleSnapshot{{Source: "drama", Revision: 1, Text: businessPolicy}}
			draft.system = system
			cloudAgentRecordSystemSegment(&policy, "business", "短剧顾问边界", businessPolicy)
			draft.policy, draft.state.Policy = policy, policy
		}
	} else if businessType == AgentPlatformBusinessType {
		if !agentProfilePromptsEnabled() {
			businessPolicy := "\n本轮是普通创作平台对话。只使用已披露的运行控制工具；没有画布、短剧、文件、媒体生成或业务读写权限。不要把普通聊天描述成已修改作品或已提交任务。\n"
			system += businessPolicy
			draft.state.Rules = []AgentRuleSnapshot{{Source: AgentPlatformBusinessType, Revision: 1, Text: businessPolicy}}
			draft.system = system
			cloudAgentRecordSystemSegment(&policy, "business", "普通平台对话边界", businessPolicy)
			draft.policy, draft.state.Policy = policy, policy
		}
	}
	canonical := cloudAgentCanonicalWithTools(system, draft.history, req.Prompt, req, draft.tools)
	if req.DramaEpisodeID != "" {
		last := len(canonical.Messages) - 1
		context := map[string]any{"role": "user", "content": renderCloudAgentDramaEpisode(req.DramaEpisodeID), cloudAgentContextSourceKey: "drama_episode"}
		canonical.Messages = append(canonical.Messages[:last], context, canonical.Messages[last])
	}
	draft.advertisedNames = cloudAgentSelectAdvertisedTools(canonical.Tools)
	if strings.TrimSpace(draft.canvasSummary) != "" && len(canonical.Messages) > 0 {
		catalog := map[string]any{
			"role":                     "user",
			"content":                  renderCloudAgentCanvasCatalog(draft.canvasSummary),
			cloudAgentContextSourceKey: "canvas_catalog",
		}
		last := canonical.Messages[len(canonical.Messages)-1]
		canonical.Messages = append(append([]map[string]any{}, canonical.Messages[:len(canonical.Messages)-1]...), catalog, last)
	}
	cloudAgentAttachMemorySnapshot(&canonical, draft.contextSnapshot.Memory)
	canonical.PromptCacheKey = cloudAgentPromptCacheKeyForRequest(req.CanvasID, cloudAgentPromptCacheIdentity(req, policy), canonical.SystemPrompt, cloudAgentToolsNamed(canonical.Tools, draft.advertisedNames))
	attachCloudAgentPlan(&canonical, draft.inheritedPlan)
	runtimeProjection := cloudAgentRuntime{
		Request: req, SkillRuntimeMode: cloudAgentSkillRuntimeNative,
		RunContext: cloudAgentRunContextForDraft(draft), Memory: draft.contextSnapshot.Memory,
	}
	projected, err := projectCloudAgentRunContext(&runtimeProjection, canonical)
	if err != nil {
		return err
	}
	draft.canonical = projected
	if err := s.prepareCloudAgentRunPrewarm(draft); err != nil {
		return err
	}
	draft.resolvedFingerprint = cpapp.CreationHash(map[string]any{"request": draft.req, "skills": draft.skillSnapshots, "capabilities": draft.capabilities})
	return s.checkCloudAgentRunContextBudget(draft)
}
func (s *Service) checkCloudAgentRunContextBudget(draft *cloudAgentRunDraft) error {
	toolTokens, err := cloudAgentToolDirectoryCost(draft.canonical.Tools, draft.id)
	if err != nil {
		return err
	}
	content := draft.canonical
	content.Tools = nil
	content.Messages = cloudAgentAppendReferenceContext(draft.creativeAnchor, content.Messages)
	projected, err := cloudAgentRequestEstimatedTokens(&content)
	if err != nil {
		return err
	}
	projected += toolTokens
	for _, skill := range draft.skillSnapshots {
		projected += int(nativeSkillIndexContextBytes(skill))
	}
	budget := s.cloudAgentContextBudgetForRequest(draft.req)
	if projected > budget.InputBudgetTokens {
		return agentCapabilityBudgetError(draft.id, "context_tokens", "", projected, budget.InputBudgetTokens, toolTokens)
	}
	return nil
}
func (s *Service) admitCloudAgentRun(draft *cloudAgentRunDraft) (*CloudAgentRun, error) {
	req, userID, id := draft.req, draft.userID, draft.id
	stepLimits, err := s.cloudAgentStepLimits()
	if err != nil {
		return nil, err
	}
	outputTokens := s.cloudAgentContextBudgetForRequest(req).MaxOutputTokens
	input := map[string]any{"mode": "text", "prompt": req.Prompt, "textHistory": draft.history, "textOptions": map[string]any{"stream": true, "thinking": cloudAgentReasoningEnabled(draft.policy.ReasoningMode), "maxOutputTokens": outputTokens}, "cloudAgent": draft.state,
		"agentRequests": map[string]any{"canonical": draft.canonical},
		"config":        map[string]any{"channelId": req.ChannelID, "channelModelKey": req.ChannelModelKey, "model": kernel.FirstNonEmpty(req.ChannelModelKey, req.Model), "systemPrompt": draft.system}}
	input["agentEngine"] = "pi"
	runtime := draft.firstStepRuntime(stepLimits)
	run, err := s.newCloudAgentExecution(userID, id, req.CanvasID, draft.linkedParentID, draft.conversationID, &runtime)
	if err != nil {
		return nil, fmt.Errorf("new agent execution: %w", err)
	}
	prepare := &creationTaskPreparation{}
	task, err := s.CreateTask(userID, CreateTaskRequest{ProjectID: agentTaskProjectID(req), Type: "canvas_text", Operation: cloudAgentHoldingOperation, Prompt: req.Prompt, Model: req.Model, LogicalModelID: req.LogicalModelID, Input: input,
		TraceID: draft.ids.TraceID, RequestID: draft.ids.RequestID,
		admission: &taskAdmission{ID: id, AgentRunID: id, MaxCharge: int64(math.Floor(req.Budget.MaxCredits * float64(billing.CreditScale))),
			Status: model.TaskStatusHolding, Stage: "等待首个模型步提交（本轮报价已预留）"},
		creationPrepare: prepare})
	if err != nil {
		if ref, readErr := s.cloudAgentRunRefFor(userID, id); readErr == nil {
			if ref.State.Fingerprint == "" || ref.State.Fingerprint != draft.fingerprint {
				return nil, agentIdempotencyConflict("幂等键已用于不同请求")
			}
			return s.CloudAgentRun(userID, ref.Identity.ID)
		}
		return nil, fmt.Errorf("create agent task: %w", err)
	}
	if err = s.SettingsSecrets.ProtectTaskSecrets(input); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	task.InputJSON = string(raw)
	if prepare.Order != nil {
		task.BillingOrderID = prepare.Order.ID
	}
	runtimePolicy, err := s.Platform().RuntimePolicy()
	if err != nil {
		return nil, err
	}
	if draft.scope != nil && draft.scope.Prepared != nil {
		*draft.scope.Prepared = repository.CloudAgentAdmission{Execution: run, Task: task, Order: prepare.Order, Skills: cloudAgentConversationSkillRows(run.ConversationID, draft.skillSnapshots)}
		return agentRunOutput(cloudAgentRunIdentity{ID: run.ID, CanvasID: run.CanvasID, Status: run.Status, Model: req.Model, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt}, draft.state), nil
	}
	if s.CreateCloudAgentHoldingRun == nil {
		return nil, canvasapp.ErrUnavailable
	}
	if err = s.CreateCloudAgentHoldingRun(run, task, prepare.Order, runtimePolicy, cloudAgentConversationSkillRows(run.ConversationID, draft.skillSnapshots)); err != nil {
		return s.cloudAgentRunStoreError(draft, runtimePolicy, err)
	}
	runOut, readErr := s.CloudAgentRun(userID, task.ID)
	if readErr != nil {
		return nil, fmt.Errorf("read created agent run: %w", readErr)
	}
	return runOut, nil
}
func (s *Service) cloudAgentRunStoreError(draft *cloudAgentRunDraft, runtimePolicy platform.RuntimePolicySetting, err error) (*CloudAgentRun, error) {
	userID, id, fingerprint := draft.userID, draft.id, draft.fingerprint
	if errors.Is(err, repository.ErrAgentMessageQuestionPending) {
		return nil, cpapp.CreationConflict(err.Error())
	}
	if errors.Is(err, repository.ErrCloudAgentStaleParent) {
		if ref, readErr := s.cloudAgentRunRefFor(userID, id); readErr == nil {
			if ref.State.Fingerprint != fingerprint {
				return nil, kernel.NewAppError(409, "幂等键已用于不同请求")
			}
			return s.CloudAgentRun(userID, id)
		}
		return nil, &kernel.AppError{Status: 409, Code: 409, Reason: "agent_conversation_stale_parent", Message: repository.ErrCloudAgentStaleParent.Error()}
	}
	if errors.Is(err, repository.ErrCreationConflict) {
		return nil, cpapp.CreationConflict("同一 Agent 对话已有新的活动运行，请刷新对话后继续")
	}
	if errors.Is(err, repository.ErrActiveTaskLimit) {
		return nil, kernel.BadAuthRequest(fmt.Sprintf("同时排队或运行的任务最多 %d 个，请等待已有任务完成", runtimePolicy.Task.ActiveTaskLimit))
	}
	if errors.Is(err, repository.ErrInsufficientCredits) {
		return nil, kernel.BadAuthRequest("积分不足，请先使用兑换码充值")
	}
	if errors.Is(err, repository.ErrLogicalModelUnavailable) {
		return nil, kernel.BadAuthRequest("所选模型已停用、归档或配置已更新，请重新选择")
	}
	if ref, readErr := s.cloudAgentRunRefFor(userID, id); readErr == nil {
		if ref.State.Fingerprint == "" || ref.State.Fingerprint != fingerprint {
			return nil, kernel.NewAppError(409, "幂等键已用于不同请求")
		}
		return s.CloudAgentRun(userID, ref.Identity.ID)
	}
	return nil, fmt.Errorf("cloud agent store: %w", err)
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
		RunContext:        cloudAgentRunContextForDraft(draft),
		Rules:             draft.state.Rules,
		RuntimeRunID:      draft.id, RuntimeTraceID: draft.ids.TraceID, RuntimeRequestID: draft.ids.RequestID,
		Request: req, Policy: draft.policy, ParentID: draft.linkedParentID, Fingerprint: draft.fingerprint,
		SkillRuntimeMode: cloudAgentSkillRuntimeNative, CreativeAnchor: draft.creativeAnchor, TextHistory: draft.history, Skills: draft.skillSnapshots,
		Canonical: draft.canonical, Decisions: map[string]string{}, Events: []CloudAgentEvent{},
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

func (s *Service) isolatedAgentSkillSelection(draft *cloudAgentRunDraft) ([]skills.SkillSelectionItem, error) {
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
func (s *Service) validateCloudAgentDraftSkillMount(draft *cloudAgentRunDraft, parent *model.CloudAgentExecution, state cloudAgentRuntime) error {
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
func (s *Service) agentDefinitionDefaultSkills(definition AgentDefinition) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.Defaults(sessionskill.Definition{BusinessType: definition.BusinessType, DefaultSkillScopes: definition.DefaultSkillScopes, SkillIDs: definition.SkillIDs, AllowUserSkills: definition.AllowUserSkills})
}
func (s *Service) cloudAgentConversationIDFor(userID, runID, parentID string) string {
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
func (s *Service) resolveRunSkills(userID, conversationID string, ids []string, newConversation bool) ([]cloudAgentSkill, error) {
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
func (s *Service) newConversationSkillSelection(userID string, ids []string) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.NewSelection(userID, ids)
}
