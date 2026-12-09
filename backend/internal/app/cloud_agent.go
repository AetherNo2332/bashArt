package app

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessioncontrol"
	"yingce/backend/internal/agent/sessionmemory"
	agentwake "yingce/backend/internal/agent/wake"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const cloudAgentOperation = "cloud_agent"

// These methods keep the existing canonical checkpoint and row-CAS authority
// behind the composition root's session-control adapter.
func (s *Service) RequireAgentControlRun(userID, runID string) error {
	if s == nil || s.repo == nil {
		return sessioncontrol.ErrUnavailable
	}
	_, err := s.cloudAgentRunRefFor(userID, runID)
	return err
}

func (s *Service) ResolveAgentConversationBinding(userID string, selector AgentConversationSelector) (model.AgentConversationBinding, error) {
	if s == nil {
		return model.AgentConversationBinding{}, sessioncontrol.ErrUnavailable
	}
	return s.agentConversationBinding(userID, selector)
}

func (s *Service) AgentControlSnapshot(run *model.CloudAgentExecution, operation string) (sessioncontrol.Run, error) {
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

func (s *Service) AuthorizeAgentControlRun(run *model.CloudAgentExecution) error {
	if s == nil || run == nil {
		return sessioncontrol.ErrUnavailable
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return err
	}
	return s.authorizeRegisteredAgentRun(run, &state)
}

func (s *Service) ApplyAgentControlDecision(run *model.CloudAgentExecution, decision sessioncontrol.Decision) error {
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

func (s *Service) AgentMediaSnapshot(run *model.CloudAgentExecution) (mediaflow.Run, error) {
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

func (s *Service) ApplyAgentMediaCommit(run *model.CloudAgentExecution, commit mediaflow.Commit) error {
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

type CloudAgentRun struct {
	AgentDefinitionID      string              `json:"agentDefinitionId,omitempty"`
	AgentDefinitionVersion int                 `json:"agentDefinitionVersion,omitempty"`
	DramaEpisodeID         string              `json:"dramaEpisodeId,omitempty"`
	Rules                  []AgentRuleSnapshot `json:"rules,omitempty"`
	ContractVersion        string              `json:"contractVersion"`
	Scope                  AgentBusinessScope  `json:"scope"`
	SkillRuntimeMode       string              `json:"skillRuntimeMode,omitempty"`
	ID                     string              `json:"id"`
	ConversationID         string              `json:"conversationId"`
	UserPrompt             string              `json:"userPrompt,omitempty"`
	IdempotencyKey         string              `json:"idempotencyKey,omitempty"`
	CanvasID               string              `json:"canvasId"`
	ParentID               string              `json:"parentId,omitempty"`
	Status                 string              `json:"status"`
	Revision               int64               `json:"revision"`
	RuntimePhase           string              `json:"runtimePhase"`
	WaitKind               string              `json:"waitKind,omitempty"`
	WaitID                 string              `json:"waitId,omitempty"`
	WaitReason             string              `json:"waitReason,omitempty"`
	CleanupPending         bool                `json:"cleanupPending,omitempty"`
	FailureMessage         string              `json:"failureMessage,omitempty"`
	PermissionMode         string              `json:"permissionMode"`
	Model                  string              `json:"model"`
	ChannelID              string              `json:"channelId,omitempty"`
	ChannelModelKey        string              `json:"channelModelKey,omitempty"`
	LogicalModelID         string              `json:"logicalModelId,omitempty"`
	CreatedAt              time.Time           `json:"createdAt"`
	UpdatedAt              time.Time           `json:"updatedAt"`
	Events                 []CloudAgentEvent   `json:"events,omitempty"`
	// 事件已全量落库，运行详情只返回一页，因此必须把"这一页在整条日志里的位置"说清楚：
	// EventSeqBase 是本次返回的首条事件之前已入库的条数（不变量 events[i].seq ==
	// eventSeqBase + i + 1），EventCount 是该运行累计事件条数，LatestSeq 可直接当作下次
	// 增量读取的 sinceSeq，EventsTruncated 表示还有更早的记录没随本次返回。
	// 这四个字段**不用 omitempty**：零值本身是有信息的位置读数（例如首条之前无记录、
	// 没有更早的记录），省略会让客户端无法区分"为 0"与"服务端没给"。
	EventSeqBase           int                               `json:"eventSeqBase"`
	EventCount             int                               `json:"eventCount"`
	LatestSeq              int                               `json:"latestSeq"`
	EventsTruncated        bool                              `json:"eventsTruncated"`
	Skills                 []cloudAgentSkill                 `json:"skills,omitempty"`
	Approval               *cloudAgentApproval               `json:"approval,omitempty"`
	SpentCredits           float64                           `json:"spentCredits"`
	Step                   int                               `json:"step"`
	ActiveMessage          map[string]string                 `json:"activeMessage,omitempty"`
	PendingDirectorPreview *CloudAgentPendingDirectorPreview `json:"pendingDirectorPreview,omitempty"`
}

type CloudAgentPendingDirectorPreview struct {
	RunID          string    `json:"runId"`
	ConversationID string    `json:"conversationId"`
	CanvasID       string    `json:"canvasId"`
	Title          string    `json:"title,omitempty"`
	NodeID         string    `json:"nodeId,omitempty"`
	SceneID        string    `json:"sceneId"`
	ShotID         string    `json:"shotId,omitempty"`
	RequestID      string    `json:"requestId"`
	Duration       float64   `json:"duration"`
	FPS            int       `json:"fps"`
	Deadline       time.Time `json:"deadline"`
}

type CloudAgentPendingDirectorPreviewPage struct {
	Items []CloudAgentPendingDirectorPreview `json:"items"`
}

// CloudAgentRunViewOptions 是运行详情的读取选项：SinceSeq 只取该序号之后的增量，
// EventLimit 覆盖默认页大小。零值即默认视图（尾部一窗）。
type CloudAgentRunViewOptions struct {
	SinceSeq   int
	EventLimit int
	FromStart  bool
}

// cloudAgentPromptMaxRunes 是运行提示词（用户输入、内部续接）共用的字符上限。
// 续接提示词由后端拼装，必须与用户提示词走同一预算，否则内部续接会在 source
// run 已经 completed 之后才因 400 被拒绝。
const cloudAgentPromptMaxRunes = 16000

func validateCloudAgentPrompt(value string, maxRunes int) error {
	if !utf8.ValidString(value) || strings.TrimSpace(value) == "" || utf8.RuneCountInString(strings.TrimSpace(value)) > maxRunes {
		return kernel.BadAuthRequest("需要有效画布和 1–16000 个字符的提示词")
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return kernel.BadAuthRequest("提示词不能包含控制字符")
		}
	}
	return nil
}

// cloudAgentRunIdentity 是渲染运行视图所需的最小身份字段。
//
// 旧 run 的身份来自根任务行；阶段 2 之后的新 run 由 Go 直接创建（run + 预授权 + 不可变快照），
// **不再有根任务**。视图层不该知道身份来自哪里，所以这里显式收敛成一份身份，
// 而不是继续传 *model.Task —— 新 run 根本没有任务行可传。
type cloudAgentRunIdentity struct {
	ID       string
	CanvasID string
	// Status 已经是 run 口径的终态字符串（completed / failed / cancelled / rejected / queued / running）。
	Status    string
	Model     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// cloudAgentTaskIdentity 把旧的根任务行映射成同一份身份，保证旧 run 的视图逐字段不变。
func cloudAgentTaskIdentity(task *model.Task) cloudAgentRunIdentity {
	status := string(task.Status)
	if task.Status == model.TaskStatusSucceeded {
		status = "completed"
	}
	return cloudAgentRunIdentity{ID: task.ID, CanvasID: task.ProjectID, Status: status,
		Model: task.Model, CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt}
}

func agentRunOutput(identity cloudAgentRunIdentity, state cloudAgentState) *CloudAgentRun {
	view := &CloudAgentRun{ID: identity.ID, CanvasID: identity.CanvasID, ParentID: state.ParentID, Status: identity.Status, PermissionMode: state.Request.PermissionMode, Model: identity.Model,
		ContractVersion: AgentSDKContractVersion, Scope: PublicAgentBusinessScope(agentBusinessScope(state.Request)), Rules: state.Rules,
		DramaEpisodeID: state.Request.DramaEpisodeID,
		UserPrompt:     state.Request.Prompt, IdempotencyKey: state.Request.IdempotencyKey,
		ChannelID: state.Request.ChannelID, ChannelModelKey: state.Request.ChannelModelKey, LogicalModelID: state.Request.LogicalModelID,
		CreatedAt: identity.CreatedAt, UpdatedAt: identity.UpdatedAt, Skills: state.Skills}
	if state.Capabilities != nil {
		view.AgentDefinitionID, view.AgentDefinitionVersion = state.Capabilities.DefinitionID, state.Capabilities.DefinitionVersion
	}
	return view
}

func (s *Service) cloudAgentTask(userID, id string) (*model.Task, cloudAgentState, error) {
	var input struct {
		Agent cloudAgentState `json:"cloudAgent"`
	}
	task, err := s.repo.TaskForUser(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = kernel.NotFound("Agent 运行不存在")
		}
		return nil, input.Agent, err
	}
	if task.Operation != cloudAgentOperation {
		return nil, input.Agent, kernel.NotFound("Agent 运行不存在")
	}
	if json.Unmarshal([]byte(task.InputJSON), &input) == nil && input.Agent.Version == 1 && task.ID == cloudAgentID(userID, input.Agent.Request.IdempotencyKey) {
		return task, input.Agent, nil
	}
	// 成功、失败和取消任务的 InputJSON 都可能按存储配额策略压缩；执行
	// 记录才是完成后轮次的持久来源。运行中如果无法解析执行记录，不能
	// 返回一个可操作的审批/活动任务状态。
	run, err := s.repo.CloudAgent(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = kernel.NotFound("Agent 运行不存在")
		}
		return nil, input.Agent, err
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		if cloudAgentTaskTerminal(task.Status) || cloudAgentRunTerminal(run.Status) {
			// 终态运行仍应可查询，但绝不从损坏的 runtime 伪造审批、权限、
			// 活动任务或技能内容。TaskForUser 已完成归属校验，画布 ID 仅
			// 使用任务自身的归属字段作为安全展示降级。
			return task, cloudAgentState{Version: 1, Request: CloudAgentRequest{CanvasID: task.ProjectID}}, nil
		}
		return nil, input.Agent, kernel.NotFound("Agent 运行不存在")
	}
	if task.ID != cloudAgentID(userID, state.Request.IdempotencyKey) || task.ProjectID != state.Request.CanvasID {
		return nil, input.Agent, kernel.NotFound("Agent 运行不存在")
	}
	input.Agent = cloudAgentState{Version: 1, SkillRuntimeMode: state.SkillRuntimeMode, Request: state.Request, ParentID: state.ParentID, Fingerprint: state.Fingerprint, CreativeAnchor: state.CreativeAnchor, Skills: state.Skills, Policy: state.Policy}
	return task, input.Agent, nil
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
func (s *Service) cloudAgentRunRefFor(userID, id string) (*cloudAgentRunRef, error) {
	if task, state, err := s.cloudAgentTask(userID, id); err == nil {
		return &cloudAgentRunRef{UserID: userID, Identity: cloudAgentTaskIdentity(task), LegacyTask: task, State: state}, nil
	}
	run, err := s.repo.CloudAgent(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.NotFound("Agent 运行不存在")
		}
		return nil, err
	}
	state, decodeErr := cloudAgentDecode(run)
	if decodeErr != nil {
		if cloudAgentRunTerminal(run.Status) {
			// 与旧路径同一合同：终态仍应可查询，但绝不从损坏的 runtime 伪造
			// 审批、权限、活动任务或技能内容。
			return &cloudAgentRunRef{UserID: userID,
				Identity: cloudAgentRunIdentity{ID: run.ID, CanvasID: run.CanvasID, Status: run.Status,
					CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt},
				State: cloudAgentState{Version: 1, Request: CloudAgentRequest{CanvasID: run.CanvasID}}}, nil
		}
		return nil, kernel.NotFound("Agent 运行不存在")
	}
	// 身份自校验与旧路径同源：运行 ID 由 (userID, 幂等键) 决定，防止越权或错挂。
	if run.ID != cloudAgentID(userID, state.Request.IdempotencyKey) {
		return nil, kernel.NotFound("Agent 运行不存在")
	}
	return &cloudAgentRunRef{UserID: userID,
		Identity: cloudAgentRunIdentity{ID: run.ID, CanvasID: run.CanvasID, Status: run.Status,
			Model: state.Request.Model, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt},
		State: cloudAgentState{Version: 1, SkillRuntimeMode: state.SkillRuntimeMode, Request: state.Request, ParentID: state.ParentID,
			Rules:        state.Rules,
			Context:      state.Context,
			Capabilities: state.Capabilities,
			Fingerprint:  state.Fingerprint, CreativeAnchor: state.CreativeAnchor, Skills: state.Skills,
			Policy: state.Policy}}, nil
}

func cloudAgentTaskTerminal(status model.TaskStatus) bool {
	return status == model.TaskStatusSucceeded || status == model.TaskStatusFailed || status == model.TaskStatusCancelled
}

func cloudAgentRunTerminal(status string) bool {
	return status == "completed" || status == "failed" || status == "cancelled" || status == "rejected"
}

func (s *Service) CloudAgentRun(userID, id string, options ...CloudAgentRunViewOptions) (*CloudAgentRun, error) {
	ref, err := s.cloudAgentRunRefFor(userID, id)
	if err != nil {
		return nil, err
	}
	// A durable execution is authoritative once it exists. In particular, do
	// not try to reconstruct/overwrite a terminal run whose task input or
	// runtime blob was compacted or damaged; the output path has a deliberately
	// read-only, minimal fallback for that case. The ensure path is only for a
	// legacy root task whose execution row has not been created yet.
	if _, lookupErr := s.repo.CloudAgent(userID, id); errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		if ref.LegacyTask == nil {
			// 没有根任务又没有执行记录：无法引导，也不能凭空造一个运行。
			return nil, kernel.NotFound("Agent 运行不存在")
		}
		if err := s.ensureCloudAgentExecution(ref.LegacyTask, ref.State); err != nil {
			return nil, err
		}
	} else if lookupErr != nil {
		return nil, lookupErr
	}
	return s.cloudAgentExecutionOutput(userID, ref.Identity, ref.State, options...)
}

// CloudAgentRunIfChanged keeps idle event streams on a small indexed read.
// The persisted revision, not a process-local notification, is authoritative
// across instances and after missed/disconnected notifications.
func (s *Service) CloudAgentRunIfChanged(userID, id string, revision int64, options ...CloudAgentRunViewOptions) (*CloudAgentRun, error) {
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
func (s *Service) CreateCloudAgentRun(ctx context.Context, userID string, req CloudAgentRequest, parentID string) (*CloudAgentRun, error) {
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
func (s *Service) newCloudAgentExecution(userID, id, canvasID, parentID, conversationID string, state *cloudAgentRuntime) (*model.CloudAgentExecution, error) {
	now := time.Now()
	run := &model.CloudAgentExecution{
		ID: id, UserID: userID, Status: "queued", Engine: "pi", Revision: 1,
		CanvasID: canvasID, ParentID: parentID, ConversationID: conversationID, CreatedAt: now, UpdatedAt: now,
	}
	if state.Capabilities != nil && state.Context != nil {
		scope := agentBusinessScope(state.Request)
		run.AgentConversationBinding = model.AgentConversationBinding{
			ScopeType: scope.Type, ScopeID: scope.ID, AgentDefinitionID: state.Capabilities.DefinitionID,
			AgentContextVersion: state.Context.Version,
		}
	}
	if parentID != "" {
		// 标题仍从父轮继承；会话归属已在建 run 前由 cloudAgentConversationIDFor 解析，
		// 这里不再重复查询，避免两处口径漂移。
		if parent, err := s.repo.CloudAgent(userID, parentID); err == nil {
			run.Title = parent.Title
		}
	}
	applyCloudAgentConversationIdentity(run, state)
	if state.SkillRuntimeMode == cloudAgentSkillRuntimeNative {
		for _, skill := range state.Skills {
			state.event(id, "native_skill_enabled", map[string]any{"skillId": skill.ID, "nativeName": skill.NativeName,
				"skillName": skill.Name, "version": kernel.FirstNonEmpty(skill.VersionLabel, skill.Version)})
		}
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
	if !state.HistoryIncludesCurrent {
		// The user's goal survives a failed first model call too. Tool facts are
		// context, not authorization to replay a write or charge a second time.
		history = append(history, providerTextMessage{Role: "user", Content: prompt})
		for _, message := range state.Canonical.Messages {
			if cloudAgentIsDeliveredInterjection(message, &state) {
				history = append(history, providerTextMessage{Role: "user", Content: stringField(message, "content")})
			}
		}
		return append(history, providerTextMessage{Role: "assistant", Content: reply})
	}
	// TextHistory 是压缩瞬间的 canonical 快照；之后只有 canonical 会追加模型回复。
	// 终态取消/失败可能没有新回复，不能拿压缩前的最后一条 assistant 伪装成新回复。
	after := state.Canonical.Messages[len(state.TextHistory):]
	for _, message := range after {
		if cloudAgentIsDeliveredInterjection(message, &state) {
			history = append(history, providerTextMessage{Role: "user", Content: stringField(message, "content")})
		}
	}
	if strings.TrimSpace(reply) != "" {
		for i := len(after) - 1; i >= 0; i-- {
			message := after[i]
			if stringField(message, "role") == "assistant" && stringField(message, "content") == reply {
				if _, hasCalls := message["tool_calls"]; !hasCalls {
					history = append(history, providerTextMessage{Role: "assistant", Content: reply})
				}
				break
			}
		}
	}
	return history
}

// SaveLegacyCanvasDocument uses the same revision/history writer as creation.
func (s *Service) SaveLegacyCanvasDocument(userID, id string, before, after json.RawMessage) error {
	if s == nil || s.AgentCanvasDocuments == nil {
		return canvasapp.ErrUnavailable
	}
	return s.AgentCanvasDocuments.SaveLegacyCanvasDocument(userID, id, before, after)
}

func (s *Service) workspaceSnapshotForUser(userID, canvasID string) (*model.AgentWorkspaceSnapshot, error) {
	return s.AgentWorkspaceRuntime.SnapshotForUser(userID, canvasID)
}
func (s *Service) StartAgentWakeListener() {
	if err := s.AgentWakeRuntime.Start(); err != nil {
		slog.Error("agent wake start failed", "error", err)
	}
}
func (s *Service) RestartAgentWakeListener(ctx context.Context) error {
	return s.AgentWakeRuntime.Restart(ctx)
}
func (s *Service) StopAgentWakeListener(ctx context.Context) error {
	return s.AgentWakeRuntime.Stop(ctx)
}
func (s *Service) currentAgentWakeHub() *agentwake.Hub { return s.AgentWakeRuntime.Current() }
func (s *Service) AgentWakeSubscription(scope string) (<-chan model.AgentWakeEvent, int64, <-chan struct{}, func()) {
	return s.AgentWakeRuntime.Subscribe(scope)
}

func (s *Service) AdminAgentMemoryDocuments(userID string, limit int) ([]AgentMemoryDocumentAdminView, error) {
	if s == nil {
		return nil, sessionmemory.ErrUnavailable
	}
	return sessionmemory.AdminDocuments(s.AgentSessionMemoryAdmin, s.memoryDocuments(), userID, limit)
}
