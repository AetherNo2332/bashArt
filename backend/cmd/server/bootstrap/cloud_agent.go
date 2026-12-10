package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"log/slog"
	"time"
	"yingce/backend/internal/agent/runlife"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessioncontrol"
	"yingce/backend/internal/agent/sessionmemory"
	agentwake "yingce/backend/internal/agent/wake"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const cloudAgentOperation = "cloud_agent"

const (
	cloudAgentGenerationSource          = "generation"
	cloudAgentLegacyGenerationsWaitKind = "generations"
	cloudAgentMaxPendingGenerations     = 16
	cloudAgentGenerationNoticeMaxEvents = 8
)

type cloudAgentPendingGeneration = mediaflow.PendingGeneration
type cloudAgentGenerationOutcome = mediaflow.GenerationOutcome

func cloudAgentQueueGenerationNotice(state *cloudAgentRuntime, outcomes []cloudAgentGenerationOutcome) error {
	if len(outcomes) == 0 {
		return nil
	}
	merged := outcomes
	kept := state.PendingInterjections[:0]
	for _, item := range state.PendingInterjections {
		if item.Source == cloudAgentGenerationSource {
			var previous []cloudAgentGenerationOutcome
			if json.Unmarshal([]byte(item.PermissionFrom), &previous) == nil {
				merged = mediaflow.MergeGenerationOutcomes(previous, outcomes, cloudAgentGenerationNoticeMaxEvents)
			}
			continue
		}
		kept = append(kept, item)
	}
	merged = mediaflow.MergeGenerationOutcomes(nil, merged, cloudAgentGenerationNoticeMaxEvents)
	if len(merged) == 0 {
		return nil
	}
	encoded, err := json.Marshal(merged)
	if err != nil {
		return err
	}
	text := mediaflow.GenerationNoticeFrom(merged, len(state.PendingGenerations))
	state.PendingInterjections = append(kept, cloudAgentInterjection{
		ID: "generation:" + merged[len(merged)-1].TaskID, Text: text,
		Source: cloudAgentGenerationSource, PermissionFrom: string(encoded), CreatedAt: time.Now(),
	})
	return nil
}

func (s *Host) settleCloudAgentPendingGenerations(run *model.CloudAgentExecution) (bool, error) {
	if run == nil {
		return false, mediaflow.ErrUnavailable
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return false, err
	}
	if len(state.PendingGenerations) == 0 {
		return false, nil
	}
	if s == nil || s.AgentMedia == nil {
		return false, mediaflow.ErrUnavailable
	}
	snapshot, err := s.AgentMediaSnapshot(run)
	if err != nil {
		return false, err
	}
	return s.AgentMedia.SettlePending(snapshot)
}
func (s *Host) settleCloudAgentGenerationsAndReload(run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	changed, err := s.settleCloudAgentPendingGenerations(run)
	if errors.Is(err, repository.ErrCreationConflict) {
		return nil, nil
	}
	if err != nil || !changed {
		return nil, err
	}
	return s.repo.CloudAgent(run.UserID, run.ID)
}
func (s *Host) SettlePendingCloudAgentGenerations() (int, error) {
	if s == nil || s.AgentMedia == nil {
		return 0, mediaflow.ErrUnavailable
	}
	return s.AgentMedia.SettleAllPending(20)
}

// These methods keep the existing canonical checkpoint and row-CAS authority
// behind the composition root's session-control adapter.
func (s *Host) RequireAgentControlRun(userID, runID string) error {
	if s == nil || s.repo == nil {
		return sessioncontrol.ErrUnavailable
	}
	_, err := s.cloudAgentRunRefFor(userID, runID)
	return err
}

func (s *Host) ResolveAgentConversationBinding(userID string, selector AgentConversationSelector) (model.AgentConversationBinding, error) {
	if s == nil {
		return model.AgentConversationBinding{}, sessioncontrol.ErrUnavailable
	}
	return s.agentConversationBinding(userID, selector)
}

func (s *Host) AgentControlSnapshot(run *model.CloudAgentExecution, operation string) (sessioncontrol.Run, error) {
	if s == nil || run == nil {
		return sessioncontrol.Run{}, sessioncontrol.ErrUnavailable
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return sessioncontrol.Run{}, err
	}
	raw, err := json.Marshal(&state)
	if err != nil {
		return sessioncontrol.Run{}, err
	}
	return sessioncontrol.Run{Status: run.Status, Checkpoint: raw,
		PermissionAllowed:     agentRunPermissionPermitted(&state, "request_approval"),
		AutoPermissionAllowed: agentRunPermissionPermitted(&state, "auto")}, nil
}

func (s *Host) AuthorizeAgentControlRun(run *model.CloudAgentExecution) error {
	if s == nil || run == nil {
		return sessioncontrol.ErrUnavailable
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return err
	}
	return s.authorizeRegisteredAgentRun(run, &state)
}

func (s *Host) ApplyAgentControlDecision(run *model.CloudAgentExecution, decision sessioncontrol.Decision) error {
	if s == nil || run == nil {
		return sessioncontrol.ErrUnavailable
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return err
	}
	if err := cloudAgentApplyCheckpointChanges(&state, decision.Changes); err != nil {
		return err
	}
	for _, event := range decision.Events {
		var payload map[string]any
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		state.event(run.ID, event.Kind, payload)
	}
	return cloudAgentSave(run, &state)
}

func (s *Host) AgentMediaSnapshot(run *model.CloudAgentExecution) (mediaflow.Run, error) {
	if s == nil || run == nil {
		return mediaflow.Run{}, mediaflow.ErrUnavailable
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return mediaflow.Run{}, err
	}
	raw, err := json.Marshal(&state)
	if err != nil {
		return mediaflow.Run{}, err
	}
	return mediaflow.Run{Identity: mediaflow.Identity{UserID: run.UserID, RunID: run.ID, Revision: run.Revision},
		CanvasID: state.Request.CanvasID, ConversationID: run.ConversationID, Status: run.Status, Checkpoint: raw}, nil
}

func (s *Host) ApplyAgentMediaCommit(run *model.CloudAgentExecution, commit mediaflow.Commit) error {
	if s == nil || run == nil {
		return mediaflow.ErrUnavailable
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return err
	}
	if err := cloudAgentApplyCheckpointChanges(&state, commit.Changes); err != nil {
		return err
	}
	for _, receipt := range commit.Receipts {
		var result any
		if len(receipt.Result) > 0 {
			if err := json.Unmarshal(receipt.Result, &result); err != nil {
				return err
			}
		}
		cloudAgentRecordToolResult(run, &state, receipt.Call, result, receipt.Cause)
	}
	for _, event := range commit.Events {
		var payload map[string]any
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		state.event(run.ID, event.Kind, payload)
	}
	if len(commit.GenerationOutcomes) > 0 {
		var outcomes []cloudAgentGenerationOutcome
		if err := json.Unmarshal(commit.GenerationOutcomes, &outcomes); err != nil {
			return err
		}
		if err := cloudAgentQueueGenerationNotice(&state, outcomes); err != nil {
			return err
		}
	}
	if commit.InvalidateCanvasRead {
		cloudAgentInvalidateReadCache(&state)
	}
	if commit.Resume {
		run.RuntimePhase, run.WaitKind, run.WaitID, run.WaitReason = "", "", "", ""
	}
	if commit.Status != "" {
		run.Status = commit.Status
	}
	if commit.FailureMessage != "" {
		run.FailureMessage = commit.FailureMessage
	}
	return cloudAgentSave(run, &state)
}

// A run is one immutable, durable model turn backed by a normal task. Subsequent
// turns reference the previous run, not a mutable in-memory conversation. This
// reuses transactional billing, worker leases, cancellation and text replay.
type CloudAgentRequest = agentruntime.CloudAgentRequest

type cloudAgentState struct {
	Capabilities *AgentCapabilitySnapshot `json:"capabilities,omitempty"`
	Context      *AgentContextSnapshot    `json:"context,omitempty"`
	Rules        []AgentRuleSnapshot      `json:"rules,omitempty"`

	Workspace        *WorkspaceSnapshot       `json:"workspace,omitempty"`
	Version          int                      `json:"version"`
	SkillRuntimeMode string                   `json:"skillRuntimeMode,omitempty"`
	Request          CloudAgentRequest        `json:"request"`
	ParentID         string                   `json:"parentId"`
	Fingerprint      string                   `json:"fingerprint"`
	CreativeAnchor   cloudAgentCreativeAnchor `json:"creativeAnchor,omitempty"`
	Plan             []cloudAgentPlanItem     `json:"plan,omitempty"`
	Skills           []cloudAgentSkill        `json:"skills,omitempty"`
	Memory           cloudAgentMemorySnapshot `json:"memory,omitempty"`
	Policy           cloudAgentPolicySnapshot `json:"policy"`
}

type CloudAgentRun = agentruntime.CloudAgentRun
type CloudAgentPendingDirectorPreview = agentruntime.CloudAgentPendingDirectorPreview
type CloudAgentPendingDirectorPreviewPage = agentruntime.CloudAgentPendingDirectorPreviewPage
type CloudAgentRunViewOptions = agentruntime.CloudAgentRunViewOptions

// cloudAgentPromptMaxRunes 是运行提示词（用户输入、内部续接）共用的字符上限。
// 续接提示词由后端拼装，必须与用户提示词走同一预算，否则内部续接会在 source
// run 已经 completed 之后才因 400 被拒绝。
const cloudAgentPromptMaxRunes = 16000

func validateCloudAgentPrompt(value string, maxRunes int) error {
	return agentruntime.ValidatePrompt(value, maxRunes)
}

// cloudAgentRunIdentity 是渲染运行视图所需的最小身份字段。
//
// 旧 run 的身份来自根任务行；阶段 2 之后的新 run 由 Go 直接创建（run + 预授权 + 不可变快照），
// **不再有根任务**。视图层不该知道身份来自哪里，所以这里显式收敛成一份身份，
// 而不是继续传 *model.Task —— 新 run 根本没有任务行可传。
type cloudAgentRunIdentity = runlife.ReadIdentity

func cloudAgentTaskIdentity(task *model.Task) cloudAgentRunIdentity {
	identity := runlife.ReadIdentity{ID: task.ID, CanvasID: task.ProjectID, Status: string(task.Status), Model: task.Model, CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt}
	return runlife.RootReadIdentity(identity)
}

func agentRunOutput(identity cloudAgentRunIdentity, state cloudAgentState) (*CloudAgentRun, error) {
	skills, err := cloudAgentPublicSkillValues(state.Skills)
	if err != nil {
		return nil, err
	}
	view := &CloudAgentRun{ID: identity.ID, CanvasID: identity.CanvasID, ParentID: state.ParentID, Status: identity.Status, PermissionMode: state.Request.PermissionMode, Model: identity.Model,
		ContractVersion: AgentSDKContractVersion, Scope: PublicAgentBusinessScope(agentBusinessScope(state.Request)), Rules: state.Rules,
		DramaEpisodeID: state.Request.DramaEpisodeID,
		UserPrompt:     state.Request.Prompt, IdempotencyKey: state.Request.IdempotencyKey,
		ChannelID: state.Request.ChannelID, ChannelModelKey: state.Request.ChannelModelKey, LogicalModelID: state.Request.LogicalModelID,
		CreatedAt: identity.CreatedAt, UpdatedAt: identity.UpdatedAt, Skills: skills}
	if state.Capabilities != nil {
		view.AgentDefinitionID, view.AgentDefinitionVersion = state.Capabilities.DefinitionID, state.Capabilities.DefinitionVersion
	}
	return view, nil
}

// The host retains the only state codec and authoritative rows. The read owner
// receives identity facts and decode errors, never a copied checkpoint.
type cloudAgentReadHost struct {
	service   *Host
	task      *model.Task
	input     cloudAgentState
	execution cloudAgentRuntime
}

func (h *cloudAgentReadHost) Missing(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
func (h *cloudAgentReadHost) Root(userID, id string) (runlife.RootTaskRead, error) {
	task, err := h.service.repo.TaskForUser(userID, id)
	if err != nil {
		return runlife.RootTaskRead{}, err
	}
	if task == nil {
		return runlife.RootTaskRead{}, runlife.ErrUnavailable
	}
	h.task = task
	var input struct {
		Agent cloudAgentState `json:"cloudAgent"`
	}
	decodeErr := json.Unmarshal([]byte(task.InputJSON), &input)
	h.input = input.Agent
	return runlife.RootTaskRead{Identity: runlife.ReadIdentity{ID: task.ID, CanvasID: task.ProjectID, Status: string(task.Status), Model: task.Model, CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt}, Operation: task.Operation, InputVersion: input.Agent.Version, IdempotencyKey: input.Agent.Request.IdempotencyKey, DecodeError: decodeErr}, nil
}
func (h *cloudAgentReadHost) Execution(userID, id string) (runlife.ExecutionRead, error) {
	run, err := h.service.repo.CloudAgent(userID, id)
	if err != nil {
		return runlife.ExecutionRead{}, err
	}
	if run == nil {
		return runlife.ExecutionRead{}, runlife.ErrUnavailable
	}
	state, decodeErr := cloudAgentDecode(run)
	h.execution = state
	return runlife.ExecutionRead{Identity: runlife.ReadIdentity{ID: run.ID, CanvasID: run.CanvasID, Status: run.Status, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt}, Request: state.Request, DecodeError: decodeErr}, nil
}
func (h *cloudAgentReadHost) project(decision runlife.ReadDecision) cloudAgentState {
	switch decision.Source {
	case runlife.ReadRootInput:
		return h.input
	case runlife.ReadMinimal:
		return cloudAgentState{Version: 1, Request: CloudAgentRequest{CanvasID: decision.Identity.CanvasID}}
	}
	state := h.execution
	value := cloudAgentState{Version: 1, SkillRuntimeMode: state.SkillRuntimeMode, Request: state.Request, ParentID: state.ParentID, Fingerprint: state.Fingerprint, CreativeAnchor: state.CreativeAnchor, Skills: state.Skills, Policy: state.Policy}
	if decision.Source == runlife.ReadExecution {
		value.Rules, value.Context, value.Capabilities = state.Rules, state.Context, state.Capabilities
	}
	return value
}
func (s *Host) cloudAgentTask(userID, id string) (*model.Task, cloudAgentState, error) {
	if s == nil || s.repo == nil {
		return nil, cloudAgentState{}, runlife.ErrUnavailable
	}
	host := &cloudAgentReadHost{service: s}
	decision, err := runlife.ReadLegacyRun(host, userID, id)
	if err != nil {
		return nil, host.input, err
	}
	return host.task, host.project(decision), nil
}

// cloudAgentRunRef 是"读一次运行"的统一结果。
//
// LegacyTask 只在"执行记录尚不存在、需要从旧根任务引导"时有值；
// 阶段 2 之后的新 run（Go 只建 run + 预授权 + 不可变快照，不建根任务）它为 nil。
type cloudAgentRunRef struct {
	UserID     string
	Identity   cloudAgentRunIdentity
	LegacyTask *model.Task
	State      cloudAgentState
}

// cloudAgentRunRefFor 解析一次运行，同时兼容两种形态。
//
// 顺序刻意是**旧路径优先**：只要根任务还在，行为与迁移前逐字段一致
// （含终态损坏 runtime 的只读降级、幂等键校验与 ProjectID 校验）。
// 只有当根任务路径失败时，才回退到"以执行记录为权威"的读取 ——
// 那正是阶段 2 之后的新 run 形态。
//
// 因此这一步是**严格增量**的：既有可读运行的行为一个都不变，
// 而此前必然 404 的"没有根任务的 run"开始可读。删除根任务（阶段 2 第 3 步）
// 只需删掉这里的旧路径分支，不必再动调用方。
func (s *Host) cloudAgentRunRefFor(userID, id string) (*cloudAgentRunRef, error) {
	if s == nil || s.repo == nil {
		return nil, runlife.ErrUnavailable
	}
	host := &cloudAgentReadHost{service: s}
	decision, err := runlife.ReadRun(host, userID, id)
	if err != nil {
		return nil, err
	}
	ref := &cloudAgentRunRef{UserID: userID, Identity: decision.Identity, State: host.project(decision)}
	if decision.Legacy {
		ref.LegacyTask = host.task
	}
	return ref, nil
}

func cloudAgentTaskTerminal(status model.TaskStatus) bool {
	return status == model.TaskStatusSucceeded || status == model.TaskStatusFailed || status == model.TaskStatusCancelled
}

func cloudAgentRunTerminal(status string) bool {
	return status == "completed" || status == "failed" || status == "cancelled" || status == "rejected"
}

func (s *Host) CloudAgentRun(userID, id string, options ...CloudAgentRunViewOptions) (*CloudAgentRun, error) {
	ref, err := s.cloudAgentRunRefFor(userID, id)
	if err != nil {
		return nil, err
	}
	if err := runlife.EnsureReadableExecution(ref.LegacyTask != nil, func() error { _, err := s.repo.CloudAgent(userID, id); return err }, func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }, func() error { return s.ensureCloudAgentExecution(ref.LegacyTask, ref.State) }); err != nil {
		return nil, err
	}
	return s.cloudAgentExecutionOutput(userID, ref.Identity, ref.State, options...)
}

// CloudAgentRunIfChanged keeps idle event streams on a small indexed read.
// The persisted revision, not a process-local notification, is authoritative
// across instances and after missed/disconnected notifications.
func (s *Host) CloudAgentRunIfChanged(userID, id string, revision int64, options ...CloudAgentRunViewOptions) (*CloudAgentRun, error) {
	current, err := s.repo.CloudAgentRevision(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("Agent 运行不存在")
	}
	if err != nil {
		return nil, err
	}
	if current == revision {
		return nil, nil
	}
	return s.CloudAgentRun(userID, id, options...)
}

// CreateCloudAgentRun validates every capability before admission. The task PK
// is deterministic per user/key. Competing requests may race, but task creation
// and credit reservation share a transaction: only one can commit.
func (s *Host) CreateCloudAgentRun(ctx context.Context, userID string, req CloudAgentRequest, parentID string) (*CloudAgentRun, error) {
	if err := normalizeAgentRequestScope(userID, &req); err != nil {
		return nil, err
	}
	return s.createCloudAgentRunScoped(ctx, userID, req, parentID, nil)
}

// newCloudAgentExecution 组装新运行的执行记录。
//
// 会话归属必须在插入前定好：EnsureCloudAgent 只会在 ConversationID 为空时去查父轮，
// 而父轮可能是一轮旧合同运行（执行记录由 Go worker 建），任何一次查不到都会让建 run 失败。
// 这里按同一语义先把会话与标题从父轮继承下来（父轮在本函数之前已被读过一次）。
type cloudAgentInitialHost struct {
	service *Host
	state   *cloudAgentRuntime
	runID   string
}

func (h cloudAgentInitialHost) ParentTitle(userID, parentID string) (string, error) {
	parent, err := h.service.repo.CloudAgent(userID, parentID)
	if err != nil {
		return "", err
	}
	if parent == nil {
		return "", runlife.ErrUnavailable
	}
	return parent.Title, nil
}
func (h cloudAgentInitialHost) Event(event runlife.InitialEvent) error {
	var payload map[string]any
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}
	h.state.event(h.runID, event.Kind, payload)
	return nil
}
func cloudAgentInitialInput(userID, id, canvasID, parentID, conversationID string, state *cloudAgentRuntime) runlife.InitialExecution {
	input := runlife.InitialExecution{UserID: userID, ID: id, CanvasID: canvasID, ParentID: parentID, ConversationID: conversationID, Request: state.Request, HasCapabilities: state.Capabilities != nil, HasContext: state.Context != nil, SkillRuntimeMode: state.SkillRuntimeMode, Now: time.Now()}
	if state.Capabilities != nil {
		input.DefinitionID = state.Capabilities.DefinitionID
	}
	if state.Context != nil {
		input.ContextVersion = state.Context.Version
	}
	if state.RunContext != nil && state.RunContext.Conversation != nil {
		facts := state.RunContext.Conversation
		input.Conversation = &runlife.InitialConversation{Name: facts.Name, ParentID: facts.ParentID, ParentName: facts.ParentName}
	}
	for _, skill := range state.Skills {
		input.Skills = append(input.Skills, runlife.InitialSkill{ID: skill.ID, NativeName: skill.NativeName, Name: skill.Name, VersionLabel: skill.VersionLabel, Version: skill.Version})
	}
	return input
}
func (s *Host) newCloudAgentExecution(userID, id, canvasID, parentID, conversationID string, state *cloudAgentRuntime) (*model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil || state == nil {
		return nil, runlife.ErrUnavailable
	}
	run, err := runlife.NewExecution(cloudAgentInitialInput(userID, id, canvasID, parentID, conversationID, state), cloudAgentInitialHost{s, state, id})
	if err != nil {
		return nil, err
	}
	if err := cloudAgentSave(run, state); err != nil {
		return nil, err
	}
	return run, nil
}

type cloudAgentDigestNode struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Title    string         `json:"title"`
	Metadata map[string]any `json:"metadata"`
}

// 轮首摘要每次运行都会重建、每一步都会重发，所以它的体积必须由构造保证有界，并且
// 绝不能因为画布太大而判死整轮（上游原来的 64KB 硬上限就是直接拒绝整轮）。
// 8KB 是我们自己的软预算：摘要只承诺存在性与规模，正文按需分页读取。
func cloudAgentContinuationHistory(history []providerTextMessage, state cloudAgentRuntime, prompt, reply string) []providerTextMessage {
	messages := make([]runlife.HistoryMessage, 0, len(state.Canonical.Messages))
	for _, message := range state.Canonical.Messages {
		_, hasCalls := message["tool_calls"]
		messages = append(messages, runlife.HistoryMessage{Role: stringField(message, "role"), Content: stringField(message, "content"), HasToolCalls: hasCalls, DeliveredInterjection: cloudAgentIsDeliveredInterjection(message, &state)})
	}
	return runlife.ContinuationHistory(history, messages, state.HistoryIncludesCurrent, len(state.TextHistory), prompt, reply)
}

// SaveLegacyCanvasDocument uses the same revision/history writer as creation.
func (s *Host) SaveLegacyCanvasDocument(userID, id string, before, after json.RawMessage) error {
	if s == nil || s.AgentCanvasDocuments == nil {
		return canvasapp.ErrUnavailable
	}
	return s.AgentCanvasDocuments.SaveLegacyCanvasDocument(userID, id, before, after)
}

func (s *Host) workspaceSnapshotForUser(userID, canvasID string) (*model.AgentWorkspaceSnapshot, error) {
	return s.AgentWorkspaceRuntime.SnapshotForUser(userID, canvasID)
}
func (s *Host) StartAgentWakeListener() {
	if err := s.AgentWakeRuntime.Start(); err != nil {
		slog.Error("agent wake start failed", "error", err)
	}
}
func (s *Host) RestartAgentWakeListener(ctx context.Context) error {
	return s.AgentWakeRuntime.Restart(ctx)
}
func (s *Host) StopAgentWakeListener(ctx context.Context) error {
	return s.AgentWakeRuntime.Stop(ctx)
}
func (s *Host) currentAgentWakeHub() *agentwake.Hub { return s.AgentWakeRuntime.Current() }
func (s *Host) AgentWakeSubscription(scope string) (<-chan model.AgentWakeEvent, int64, <-chan struct{}, func()) {
	return s.AgentWakeRuntime.Subscribe(scope)
}

func (s *Host) AdminAgentMemoryDocuments(userID string, limit int) ([]AgentMemoryDocumentAdminView, error) {
	if s == nil {
		return nil, sessionmemory.ErrUnavailable
	}
	return sessionmemory.AdminDocuments(s.AgentSessionMemoryAdmin, s.memoryDocuments(), userID, limit)
}
