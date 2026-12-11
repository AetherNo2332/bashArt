package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/agent/runlife"
	runliestore "yingce/backend/internal/agent/runlife/store"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessioncontrol"
	"yingce/backend/internal/agent/sessionmemory"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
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
	if s == nil {
		return false, mediaflow.ErrUnavailable
	}
	return cloudAgentMediaSettlement(s.AgentMedia, s, s.repo.CloudAgent).Settle(run)
}
func (s *Host) settleCloudAgentGenerationsAndReload(run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	if s == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return cloudAgentMediaSettlement(s.AgentMedia, s, s.repo.CloudAgent).SettleAndReload(run)
}
func (s *Host) SettlePendingCloudAgentGenerations() (int, error) {
	if s == nil {
		return 0, mediaflow.ErrUnavailable
	}
	return cloudAgentMediaSettlement(s.AgentMedia, s, s.repo.CloudAgent).SettleAll(20)
}

// cloudAgentMediaSnapshotter keeps Host out of the settlement adapter.
type cloudAgentMediaSnapshotter interface {
	AgentMediaSnapshot(*model.CloudAgentExecution) (mediaflow.Run, error)
}

// cloudAgentMediaSettlement binds the single checkpoint codec and row reload to
// the media settlement owner without carrying Host into a boundary type.
func cloudAgentMediaSettlement(runtime *mediaflow.Runtime, snapshotter cloudAgentMediaSnapshotter, reload func(string, string) (*model.CloudAgentExecution, error)) mediaflow.Settlement {
	return mediaflow.Settlement{
		Runtime: runtime,
		Source: cloudAgentMediaSettlementSource{
			pending:  cloudAgentPendingGenerationExists,
			snapshot: snapshotter.AgentMediaSnapshot,
			reload:   reload,
		},
		Conflict: func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) },
	}
}

type cloudAgentMediaSettlementSource struct {
	pending  func(*model.CloudAgentExecution) (bool, error)
	snapshot func(*model.CloudAgentExecution) (mediaflow.Run, error)
	reload   func(string, string) (*model.CloudAgentExecution, error)
}

func (s cloudAgentMediaSettlementSource) Pending(run *model.CloudAgentExecution) (bool, error) {
	return s.pending(run)
}
func (s cloudAgentMediaSettlementSource) Snapshot(run *model.CloudAgentExecution) (mediaflow.Run, error) {
	return s.snapshot(run)
}
func (s cloudAgentMediaSettlementSource) Reload(userID, runID string) (*model.CloudAgentExecution, error) {
	return s.reload(userID, runID)
}
func cloudAgentPendingGenerationExists(run *model.CloudAgentExecution) (bool, error) {
	state, err := cloudAgentDecode(run)
	if err != nil {
		return false, err
	}
	return len(state.PendingGenerations) > 0, nil
}

// These methods keep the existing canonical checkpoint and row-CAS authority
// behind the composition root's session-control adapter.
func (s *Host) RequireAgentControlRun(userID, runID string) error {
	if s == nil || s.repo == nil {
		return sessioncontrol.ErrUnavailable
	}
	return runliestore.NewRunReader(s.repo, cloudAgentDecode, cloudAgentRootFacts, cloudAgentExecutionRequest, cloudAgentProjectRead).Require(userID, runID)
}

func (s *Host) ResolveAgentConversationBinding(userID string, selector AgentConversationSelector) (model.AgentConversationBinding, error) {
	if s == nil {
		return model.AgentConversationBinding{}, sessioncontrol.ErrUnavailable
	}
	return s.agentConversationBinding(userID, selector)
}

func (s *Host) AgentControlSnapshot(run *model.CloudAgentExecution, operation string) (sessioncontrol.Run, error) {
	if s == nil {
		return sessioncontrol.Run{}, sessioncontrol.ErrUnavailable
	}
	return sessioncontrol.SnapshotRun(run, operation, cloudAgentControlRunCodec(s))
}

func (s *Host) AuthorizeAgentControlRun(run *model.CloudAgentExecution) error {
	if s == nil {
		return sessioncontrol.ErrUnavailable
	}
	return sessioncontrol.AuthorizeRun(run, cloudAgentControlRunCodec(s))
}

func (s *Host) ApplyAgentControlDecision(run *model.CloudAgentExecution, decision sessioncontrol.Decision) error {
	if s == nil {
		return sessioncontrol.ErrUnavailable
	}
	return sessioncontrol.ApplyDecision(run, decision, cloudAgentControlRunCodec(s))
}

// cloudAgentRunAuthorizer keeps Host out of the control codec adapter.
type cloudAgentRunAuthorizer interface {
	authorizeRegisteredAgentRun(*model.CloudAgentExecution, *cloudAgentRuntime) error
}

// cloudAgentControlRunCodec binds the canonical checkpoint and registered-run
// authorization to the session-control owner without changing either.
func cloudAgentControlRunCodec(authorizer cloudAgentRunAuthorizer) sessioncontrol.RunCodec[cloudAgentRuntime] {
	return sessioncontrol.RunCodec[cloudAgentRuntime]{
		Decode:            cloudAgentDecode,
		PermissionAllowed: agentRunPermissionPermitted,
		Authorize:         authorizer.authorizeRegisteredAgentRun,
		ApplyChanges: func(state *cloudAgentRuntime, changes []checkpointpatch.Change) error {
			return cloudAgentApplyCheckpointChanges(state, changes)
		},
		Event: func(run *model.CloudAgentExecution, state *cloudAgentRuntime, kind string, raw json.RawMessage) error {
			var payload map[string]any
			if err := json.Unmarshal(raw, &payload); err != nil {
				return err
			}
			state.event(run.ID, kind, payload)
			return nil
		},
		Save: cloudAgentSave,
	}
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
	return mediaflow.NewRun(run, state.Request.CanvasID, raw), nil
}

func (s *Host) ApplyAgentMediaCommit(run *model.CloudAgentExecution, commit mediaflow.Commit) error {
	if s == nil || run == nil {
		return mediaflow.ErrUnavailable
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return err
	}
	return mediaflow.ApplyCommit(commit, mediaflow.CommitPorts{
		ApplyChanges: func(changes []checkpointpatch.Change) error {
			return cloudAgentApplyCheckpointChanges(&state, changes)
		},
		Receipt: func(call mediaflow.Call, raw json.RawMessage, cause error) error {
			var result any
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &result); err != nil {
					return err
				}
			}
			cloudAgentRecordToolResult(run, &state, call, result, cause)
			return nil
		},
		Event: func(kind string, raw json.RawMessage) error {
			var payload map[string]any
			if err := json.Unmarshal(raw, &payload); err != nil {
				return err
			}
			state.event(run.ID, kind, payload)
			return nil
		},
		GenerationOutcomes: func(outcomes []mediaflow.GenerationOutcome) error {
			return cloudAgentQueueGenerationNotice(&state, outcomes)
		},
		InvalidateCanvasRead: func() { cloudAgentInvalidateReadCache(&state) },
		ApplyRun: func(commit mediaflow.Commit) {
			if commit.Resume {
				run.RuntimePhase, run.WaitKind, run.WaitID, run.WaitReason = "", "", "", ""
			}
			if commit.Status != "" {
				run.Status = commit.Status
			}
			if commit.FailureMessage != "" {
				run.FailureMessage = commit.FailureMessage
			}
		},
		Save: func() error { return cloudAgentSave(run, &state) },
	})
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

// The read owner returns identity facts and decode errors; the host keeps the
// only state codec and authoritative rows.
func cloudAgentRootFacts(state cloudAgentState) (int, string) {
	return state.Version, state.Request.IdempotencyKey
}

func cloudAgentExecutionRequest(state cloudAgentRuntime) CloudAgentRequest {
	return state.Request
}

func cloudAgentProjectRead(decision runlife.ReadDecision, input cloudAgentState, execution cloudAgentRuntime) cloudAgentState {
	switch decision.Source {
	case runlife.ReadRootInput:
		return input
	case runlife.ReadMinimal:
		return cloudAgentState{Version: 1, Request: CloudAgentRequest{CanvasID: decision.Identity.CanvasID}}
	}
	value := cloudAgentState{Version: 1, SkillRuntimeMode: execution.SkillRuntimeMode, Request: execution.Request, ParentID: execution.ParentID, Fingerprint: execution.Fingerprint, CreativeAnchor: execution.CreativeAnchor, Skills: execution.Skills, Policy: execution.Policy}
	if decision.Source == runlife.ReadExecution {
		value.Rules, value.Context, value.Capabilities = execution.Rules, execution.Context, execution.Capabilities
	}
	return value
}

// cloudAgentRunRef is the runlife read result projected into the bootstrap
// state shape. LegacyTask is only set when a root task seeds the execution.
type cloudAgentRunRef = runliestore.RunRef[cloudAgentState]

// cloudAgentRunRefFor resolves one run, preserving the legacy-root-first read
// order and the execution-authoritative fallback for newer runs.
func (s *Host) cloudAgentRunRefFor(userID, id string) (*cloudAgentRunRef, error) {
	if s == nil || s.repo == nil {
		return nil, runlife.ErrUnavailable
	}
	ref, err := runliestore.NewRunReader(s.repo, cloudAgentDecode, cloudAgentRootFacts, cloudAgentExecutionRequest, cloudAgentProjectRead).Resolve(userID, id)
	if err != nil {
		return nil, err
	}
	return &ref, nil
}

func cloudAgentTaskTerminal(status model.TaskStatus) bool {
	return status == model.TaskStatusSucceeded || status == model.TaskStatusFailed || status == model.TaskStatusCancelled
}

func cloudAgentRunTerminal(status string) bool {
	return status == "completed" || status == "failed" || status == "cancelled" || status == "rejected"
}

func (s *Host) CloudAgentRun(userID, id string, options ...CloudAgentRunViewOptions) (*CloudAgentRun, error) {
	if s == nil || s.repo == nil {
		return nil, runlife.ErrUnavailable
	}
	ref, err := runliestore.NewRunReader(s.repo, cloudAgentDecode, cloudAgentRootFacts, cloudAgentExecutionRequest, cloudAgentProjectRead).LoadReadable(userID, id, func(task *model.Task, state cloudAgentState) error {
		return s.ensureCloudAgentExecution(task, state)
	})
	if err != nil {
		return nil, err
	}
	return cloudAgentExecutionOutput(cloudAgentOutputDeps{
		run: s.repo.CloudAgent, task: s.repo.TaskForUser, orders: s.repo.BillingOrdersByTaskIDs,
		events: s.cloudAgentRunEventsForView, eventCount: s.cloudAgentRunEventCount,
	}, userID, ref.Identity, ref.State, options...)
}

// CloudAgentRunIfChanged keeps idle event streams on a small indexed read.
// The persisted revision, not a process-local notification, is authoritative
// across instances and after missed/disconnected notifications.
func (s *Host) CloudAgentRunIfChanged(userID, id string, revision int64, options ...CloudAgentRunViewOptions) (*CloudAgentRun, error) {
	if s == nil {
		return nil, runlife.ErrUnavailable
	}
	changed, err := runliestore.NewRunReader(s.repo, cloudAgentDecode, cloudAgentRootFacts, cloudAgentExecutionRequest, cloudAgentProjectRead).ChangedSince(userID, id, revision)
	if err != nil {
		return nil, err
	}
	if !changed {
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

func (s *Host) StartAgentWakeListener() {
	if s != nil {
		s.AgentWakeRuntime.StartAndLog()
	}
}
func (s *Host) RestartAgentWakeListener(ctx context.Context) error {
	return s.AgentWakeRuntime.Restart(ctx)
}
func (s *Host) StopAgentWakeListener(ctx context.Context) error {
	return s.AgentWakeRuntime.Stop(ctx)
}
func (s *Host) AgentWakeSubscription(scope string) (<-chan model.AgentWakeEvent, int64, <-chan struct{}, func()) {
	return s.AgentWakeRuntime.Subscribe(scope)
}

func (s *Host) AdminAgentMemoryDocuments(userID string, limit int) ([]AgentMemoryDocumentAdminView, error) {
	if s == nil {
		return nil, sessionmemory.ErrUnavailable
	}
	return sessionmemory.AdminDocuments(s.AgentSessionMemoryAdmin, s.memoryDocuments(), userID, limit)
}
