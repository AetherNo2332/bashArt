package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agent/profiles"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionconversation"
	"yingce/backend/internal/agent/sessionevent"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/correlation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17SessionConversationStore struct{ repo *repository.Repository }

type step17SessionConversationHost struct{ svc *Host }

func (h *step17SessionConversationHost) ConversationBinding(userID string, selector agentruntime.AgentConversationSelector) (model.AgentConversationBinding, error) {
	return h.svc.ResolveAgentConversationBinding(userID, selector)
}
func (h *step17SessionConversationHost) PublicScope(scope agentruntime.BusinessScope) agentruntime.BusinessScope {
	return cloudAgentPublicBusinessScope(scope)
}
func (h *step17SessionConversationHost) RunJSON(userID, id string) (json.RawMessage, error) {
	view, err := h.svc.CloudAgentRun(userID, id)
	if err != nil {
		return nil, err
	}
	return json.Marshal(view)
}
func newStep17SessionHistory(repo *repository.Repository, svc *Host) (*sessionconversation.History, error) {
	if repo == nil || svc == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	host := &step17SessionConversationHost{svc: svc}
	return &sessionconversation.History{Store: &step17SessionConversationStore{repo: repo}, Binding: host, Reader: host, ContextVersion: profiles.ContextContractVersion, Family: &step17SessionFamilyStore{repo: repo}}, nil
}

var _ sessionconversation.HistoryStore = (*step17SessionConversationStore)(nil)

func step17SessionCursor(cursor *sessionconversation.Cursor) *repository.CloudAgentHistoryCursor {
	if cursor == nil {
		return nil
	}
	return &repository.CloudAgentHistoryCursor{CreatedAt: cursor.CreatedAt, ID: cursor.ID}
}

func (s *step17SessionConversationStore) Conversations(userID string, cursor *sessionconversation.Cursor, limit int, binding model.AgentConversationBinding) ([]model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversations(userID, "", step17SessionCursor(cursor), limit, binding)
}

func (s *step17SessionConversationStore) Runs(userID, conversationID string, cursor *sessionconversation.Cursor, limit int) ([]model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversationRuns(userID, conversationID, step17SessionCursor(cursor), limit)
}

func (s *step17SessionConversationStore) QueueSummaries(userID string, ids []string) ([]sessionconversation.QueueSummary, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	rows, err := s.repo.AgentMessageQueueSummaries(userID, ids)
	if err != nil {
		return nil, err
	}
	result := make([]sessionconversation.QueueSummary, 0, len(rows))
	for id, row := range rows {
		result = append(result, sessionconversation.QueueSummary{ConversationID: id, Revision: row.Revision, QueuedCount: row.QueuedCount, Paused: row.Paused})
	}
	return result, nil
}

func (s *step17SessionConversationStore) Target(userID, id string, conversation bool) (*model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	var row *model.CloudAgentExecution
	var err error
	if conversation {
		row, err = s.repo.LatestAgentConversationRun(userID, id)
	} else {
		row, err = s.repo.CloudAgentControlRow(userID, id)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("Agent 会话或运行不存在")
	}
	return row, err
}

func (s *step17SessionConversationStore) Exists(userID, conversationID string) (bool, error) {
	if s == nil || s.repo == nil {
		return false, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversationExists(userID, conversationID)
}

func (s *step17SessionConversationStore) Archive(userID, conversationID string) error {
	if s == nil || s.repo == nil {
		return sessionconversation.ErrUnavailable
	}
	return s.repo.ArchiveCloudAgentConversation(userID, conversationID)
}

// Family directory and queue reads use the same owner-scoped repository.
type step17SessionFamilyStore struct{ repo *repository.Repository }

func (s *step17SessionFamilyStore) Run(userID, id string) (*model.CloudAgentExecution, error) {
	return s.repo.CloudAgent(userID, id)
}
func (s *step17SessionFamilyStore) Directory(userID, canvasID string) ([]model.CloudAgentExecution, error) {
	return s.repo.CloudAgentConversations(userID, canvasID, nil, sessionconversation.DirectoryLimit)
}
func (s *step17SessionFamilyStore) FamilyRuns(userID, id string) ([]model.CloudAgentExecution, error) {
	return s.repo.CloudAgentConversationRuns(userID, id, nil, sessionconversation.DirectoryLimit)
}
func (s *step17SessionFamilyStore) FamilyEvents(userID, id string) ([]sessionconversation.FamilyEvent, error) {
	rows, err := s.repo.CloudAgentEventRecords(userID, id, 0, sessionconversation.EventLimit)
	if err != nil {
		return nil, err
	}
	events := make([]sessionconversation.FamilyEvent, 0, len(rows))
	for _, row := range rows {
		event := sessionevent.FromRecord(row)
		var payload sessionconversation.FamilyPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return nil, err
		}
		events = append(events, sessionconversation.FamilyEvent{ID: event.EventID, Kind: event.Type, Payload: payload, CreatedAt: event.CreatedAt})
	}
	return events, nil
}
func (s *step17SessionFamilyStore) Latest(userID, id string) (*model.CloudAgentExecution, error) {
	return s.repo.LatestAgentConversationRun(userID, id)
}
func (s *step17SessionFamilyStore) MessageByKey(userID, key string) (*model.AgentQueuedMessage, error) {
	return s.repo.AgentMessageByKey(userID, key)
}
func (s *step17SessionFamilyStore) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

func (s *Host) sessionConversationFamily() sessionconversation.Family {
	family := sessionconversation.Family{Focus: cloudAgentFocusResolver{s}}
	if s != nil && s.AgentSessionHistory != nil {
		family.Store = s.AgentSessionHistory.Family
	}
	if s != nil {
		family.Host.Send = s.sendAgentConversationMessage
		family.Host.Receipt = s.agentMessageReceipt
	}
	return family
}
func cloudAgentFamilyEvents(state *cloudAgentRuntime) []sessionconversation.FamilyEvent {
	if state == nil {
		return nil
	}
	events := make([]sessionconversation.FamilyEvent, 0, len(state.Events))
	for _, event := range state.Events {
		payload := event.Payload
		events = append(events, sessionconversation.FamilyEvent{ID: event.EventID, Kind: event.Type, Payload: sessionconversation.FamilyPayload{ConversationID: stringField(payload, "conversationId"), ChildID: stringField(payload, "childId"), Name: stringField(payload, "name"), RunID: stringField(payload, "runId"), ParentID: stringField(payload, "parentConversationId"), ChildConversationID: stringField(payload, "childConversationId")}, CreatedAt: event.CreatedAt})
	}
	return events
}
func cloudAgentConversationFact(state *cloudAgentRuntime) *sessionconversation.Facts {
	if state != nil && state.RunContext != nil {
		return state.RunContext.Conversation
	}
	return nil
}
func (s *Host) cloudAgentConversationParentID(run *model.CloudAgentExecution, state *cloudAgentRuntime) string {
	return s.sessionConversationFamily().ParentID(run, cloudAgentFamilyEvents(state), cloudAgentConversationFact(state))
}
func (s *Host) cloudAgentConversationCreate(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentConversationCreation, error) {
	if state == nil {
		return cloudAgentConversationCreation{}, sessionconversation.ErrUnavailable
	}
	family := s.sessionConversationFamily()
	family.Host.Create = func(req CloudAgentRequest, facts sessionconversation.Facts) (sessionconversation.Creation, error) {
		ctx := context.Background()
		if parentTask, err := s.repo.TaskForUser(run.UserID, state.ActiveTaskID); err == nil && parentTask != nil {
			ctx = correlation.WithRequest(ctx, correlation.IDs{RequestID: parentTask.RequestID, TraceID: parentTask.TraceID})
		}
		child, err := s.createCloudAgentRunScoped(ctx, run.UserID, req, "", &cloudAgentRunScope{PresetLookupSnapshots: append([]cloudAgentSkill(nil), state.Skills...), ConversationFacts: &facts})
		if err != nil {
			return sessionconversation.Creation{}, err
		}
		return sessionconversation.Creation{ConversationID: child.ConversationID, RunID: child.ID}, nil
	}
	created, err := family.Create(run, state.Request, call.Function.Arguments)
	if err != nil {
		return cloudAgentConversationCreation{}, err
	}
	if created.Fresh {
		value := created.Creation
		state.event(run.ID, "conversation_created", map[string]any{"name": value.Name, "conversationId": value.ConversationID, "runId": value.RunID, "promptSummary": value.PromptSummary})
	}
	return created.Creation, nil
}
func (s *Host) cloudAgentConversationSend(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if state == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	result, err := s.sessionConversationFamily().Send(run, state.Request, cloudAgentFamilyEvents(state), cloudAgentConversationFact(state), call.ID, call.Function.Arguments)
	if err != nil {
		return nil, err
	}
	return map[string]any{"conversationName": result.ConversationName, "delivered": result.Delivered, "messageId": result.MessageID}, nil
}
func (s *Host) cloudAgentConversationStatus(run *model.CloudAgentExecution, state *cloudAgentRuntime) (any, error) {
	items, err := s.sessionConversationFamily().Status(run, cloudAgentFamilyEvents(state))
	if err != nil {
		return nil, err
	}
	projected := make([]map[string]any, 0, len(items))
	for _, item := range items {
		projected = append(projected, map[string]any{"name": item.Name, "state": item.State})
	}
	return map[string]any{"conversations": projected}, nil
}
func (s *Host) dispatchCloudAgentConversationTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
	if !allowed {
		return nil
	}
	var result any
	var err error
	switch call.Function.Name {
	case "conversation_status":
		result, err = s.cloudAgentConversationStatus(run, state)
	case "conversation_create":
		var value cloudAgentConversationCreation
		value, err = s.cloudAgentConversationCreate(run, state, call)
		if err == nil {
			result = map[string]any{"conversationName": value.Name}
		}
	case "conversation_send":
		result, err = s.cloudAgentConversationSend(run, state, call)
	default:
		err = agentCapabilityConfigurationError("会话工具执行器不匹配", call.Function.Name)
	}
	return s.recordCloudAgentToolReceipt(run, state, call, result, err)
}

// PiMessageCheckpoint 是 Worker 提交的一条 Pi 消息检查点；定义归 internal/agent/pi。
type PiMessageCheckpoint = pi.MessageCheckpoint

// Compatibility for existing app callers outside the Pi slice.
func piAssistantText(content any) string {
	return pi.AssistantText(content)
}

// cloudAgentCommitPiInterjections acknowledges delivery only inside the same
// transaction as the Pi user checkpoint and its session entries.
func cloudAgentCommitPiInterjections(runID string, state *cloudAgentRuntime, ids []string, content any) error {
	if state == nil || len(ids) == 0 {
		return nil
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return err
	}
	checkpoint, err := piStateCheckpoint(state)
	if err != nil {
		return err
	}
	pending := make([]pi.InterjectionDelivery, 0, len(state.PendingInterjections))
	for _, item := range state.PendingInterjections {
		pending = append(pending, pi.InterjectionDelivery{ID: item.ID, Text: item.Text, Content: cloudAgentInterjectionContent(item), Source: cloudAgentInterjectionSource(item)})
	}
	next, delivered, err := pi.DeliverCheckpointInterjections(checkpoint, ids, raw, pending)
	if err != nil {
		return err
	}
	if err := piAdoptCheckpoint(next,
		piCheckpointTarget("pendingInterjections", &state.PendingInterjections),
		piCheckpointTarget("interjectionIds", &state.InterjectionIDs),
		piCheckpointTarget("completionNudgeAttempt", &state.CompletionNudgeAttempt),
		piCheckpointTarget("completionNudges", &state.CompletionNudges),
		piCheckpointTarget("completionNudgeFingerprint", &state.CompletionNudgeFingerprint),
		piCheckpointTarget("canonical.toolChoice", &state.Canonical.ToolChoice)); err != nil {
		return err
	}
	for _, item := range delivered {
		state.event(runID, item.Source+"_delivered", map[string]any{"messageId": item.ID, "text": item.Text})
	}
	return nil
}

type PiCheckpointMessageOutcome = pi.CheckpointOutcome

// piCheckpointMessage 是检查点里 Go 需要校验并投影进运行事件的最小消息视图。
type piCheckpointMessage = pi.CheckpointMessage

// piCheckpointCommit carries one validated checkpoint into its CAS transaction
// and returns the session revision the transaction produced.
type piCheckpointCommit struct {
	userID, runID          string
	input                  PiMessageCheckpoint
	message                piCheckpointMessage
	sessionEntries         []model.CloudAgentPiEntry
	assistantText          string
	reasoningText          string
	publishAssistantText   bool
	updatedSessionRevision int64
}

// PiCheckpointMessageOutcome makes an in-flight checkpoint harmless when a
// user cancellation or another terminal transition wins the race. It never
// writes a new message after terminal state has been committed.
func (s *Host) PiCheckpointMessageOutcome(userID, runID, owner string, input PiMessageCheckpoint) (PiCheckpointMessageOutcome, error) {
	return pi.CommitCheckpointOutcome(pi.CheckpointOutcomePorts{
		Lease: func() (string, bool, error) {
			run, err := s.piAgentLeasedRun(userID, runID, owner)
			if err != nil {
				return "", false, err
			}
			return run.Status, cloudAgentRunTerminal(run.Status), nil
		},
		TerminalAfterFailure: func() (string, bool) {
			run, terminal := s.piTerminalRunAfterLeaseFailure(userID, runID, owner)
			if !terminal {
				return "", false
			}
			return run.Status, true
		},
		Commit: func() (int64, error) { return s.PiCheckpointMessageResult(userID, runID, owner, input) },
	})
}

// PiCheckpointMessage commits an assistant message and its model-task acknowledgement
// in one database transaction. A retry with the same sequence and body is a no-op.
func (s *Host) PiCheckpointMessage(userID, runID, owner string, input PiMessageCheckpoint) error {
	_, err := s.PiCheckpointMessageResult(userID, runID, owner, input)
	return err
}

func (s *Host) PiCheckpointMessageResult(userID, runID, owner string, input PiMessageCheckpoint) (int64, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		return 0, err
	}
	message, err := piValidateMessageCheckpoint(input)
	if err != nil {
		return 0, err
	}
	sessionEntries, err := s.piCheckpointSessionEntries(userID, runID, run, input)
	if err != nil {
		return 0, err
	}
	// 旧 SSE 合同在模型每次返回正文时发 assistant_message（含"正文 + 工具调用"同时出现的
	// 过程说明，见 cloud_agent_runtime.go 的 result.Text != "" 分支）。Pi 路径原先只在
	// PiNoToolTurn（无工具调用的收尾步骤）发这条事件，模型"边做边说"时前端会丢掉过程消息。
	// 这里与检查点同事务补发，payload 与旧路径保持一致。
	assistantText := pi.AssistantText(message.Content)
	if message.Text != "" {
		assistantText = message.Text
	}
	commit := &piCheckpointCommit{
		userID: userID, runID: runID, input: input, message: message, sessionEntries: sessionEntries,
		assistantText: assistantText,
		// 推理正文同样有既有 SSE 事件（cloud_agent_runtime.go 的 reasoning_message）。
		reasoningText: pi.ReasoningText(message.Content),
		// Billed steps without tools are published by PiNoToolTurn after its completion
		// gate. Publishing them here first duplicates candidates and leaks rejected or
		// truncated text before that gate has classified the provider stop reason.
		publishAssistantText: input.TaskID == "",
	}
	err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		return s.piCommitMessageCheckpoint(repo, current, commit)
	})
	if err != nil {
		return 0, err
	}
	return commit.updatedSessionRevision, nil
}

// piValidateMessageCheckpoint checks the checkpoint envelope before any read.
func piValidateMessageCheckpoint(input PiMessageCheckpoint) (piCheckpointMessage, error) {
	message, err := pi.ValidateMessageCheckpoint(input)
	if err != nil {
		return message, kernel.WrapAppError(400, err.Error(), err)
	}
	return message, nil
}

// piCheckpointSessionEntries resolves the Pi session and decodes the v3 entries
// that commit together with the message checkpoint.
func (s *Host) piCheckpointSessionEntries(userID, runID string, run *model.CloudAgentExecution, input PiMessageCheckpoint) ([]model.CloudAgentPiEntry, error) {
	var sessionID string
	if len(input.SessionEntries) > 0 {
		session, _, err := s.repo.CloudAgentPiSession(userID, kernel.FirstNonEmpty(run.ConversationID, run.ID))
		if err != nil {
			return nil, err
		}
		sessionID = session.ID
	}
	entries, err := pi.DecodeCheckpointSessionEntries(input.SessionEntries)
	if err != nil {
		return nil, err
	}
	var rows []model.CloudAgentPiEntry
	for _, entry := range entries {
		rows = append(rows, model.CloudAgentPiEntry{SessionID: sessionID, EntryID: entry.ID, ParentID: entry.ParentID, UserID: userID, RunID: runID, EntryJSON: string(entry.Raw)})
	}
	return rows, nil
}

type cloudAgentPiCheckpointStore interface {
	cloudAgentPiTaskStore
	AppendCloudAgentPiSessionEntries(userID, conversationID, runID string, expectedRevision int64, activeLeafID string, entries []model.CloudAgentPiEntry) (int64, error)
	APICallLogUsageForTask(userID, taskID string) (model.ApiCallLog, bool, error)
}

// piCommitMessageCheckpoint runs inside MutateCloudAgent. A retry of a stored
// sequence is only re-verified; a new sequence updates state and appends.
func (s *Host) piCommitMessageCheckpoint(store cloudAgentPiCheckpointStore, current *model.CloudAgentExecution, commit *piCheckpointCommit) error {
	records := make([]pi.CheckpointRecord, 0, len(current.Transcript))
	for _, record := range current.Transcript {
		if record.Kind == cloudAgentMessageKindPi {
			records = append(records, pi.CheckpointRecord{Sequence: record.Sequence, Message: json.RawMessage(record.MessageJSON)})
		}
	}
	var state cloudAgentRuntime
	return pi.CommitMessage(commit.input, records, pi.CheckpointCommitPorts{
		Apply: func() error {
			var err error
			state, err = cloudAgentDecode(current)
			if err != nil {
				return err
			}
			return s.piApplyCheckpointToState(store, current, &state, commit)
		},
		AcknowledgeInterjections: func() error {
			if len(commit.input.InterjectionIDs) == 0 {
				return nil
			}
			return cloudAgentCommitPiInterjections(commit.runID, &state, commit.input.InterjectionIDs, commit.message.Content)
		},
		Save: func() error { return cloudAgentSave(current, &state) },
		AppendTranscript: func() {
			current.Transcript = append(current.Transcript, model.CloudAgentMessageRecord{RunID: commit.runID, UserID: commit.userID, Kind: cloudAgentMessageKindPi, Sequence: commit.input.Sequence, MessageJSON: string(commit.input.Message)})
			current.MessageCount = len(current.Transcript)
		},
		Publish: func() error { return piPublishCheckpointMessages(current, &state, commit) }, AppendSession: func() error { return piAppendCheckpointSession(store, current, commit) },
		DeliveredInterjections: func() ([]string, error) {
			decoded, err := cloudAgentDecode(current)
			return decoded.InterjectionIDs, err
		},
	})
}

// piAppendCheckpointSession advances the Pi session tree in the same transaction.
func piAppendCheckpointSession(store cloudAgentPiCheckpointStore, current *model.CloudAgentExecution, commit *piCheckpointCommit) error {
	input := commit.input
	if input.SessionRevision > 0 || len(input.SessionEntries) > 0 || input.ActiveLeafID != "" {
		revision, err := store.AppendCloudAgentPiSessionEntries(
			commit.userID, current.ConversationID, commit.runID, input.SessionRevision, input.ActiveLeafID, commit.sessionEntries,
		)
		if err != nil {
			return err
		}
		commit.updatedSessionRevision = revision
	}
	return nil
}

// piCheckpointModelTaskOutput binds the assistant checkpoint to its succeeded
// model task and decides whether the process text is published.
func (s *Host) piCheckpointModelTaskOutput(store cloudAgentPiCheckpointStore, state *cloudAgentRuntime, commit *piCheckpointCommit) error {
	publish, err := pi.ApplyModelCheckpoint(commit.input, pi.CheckpointModelFacts{ActiveTaskID: state.ActiveTaskID, Role: commit.message.Role, Step: state.Step}, pi.CheckpointModelPorts{
		Read: func(id string) (pi.NativeTask, error) {
			task, err := store.TaskForUser(commit.userID, id)
			if err != nil {
				return pi.NativeTask{}, err
			}
			return piNativeTaskView(task), nil
		},
		Disposition: func(stop string) string { return cloudAgentStepStopDisposition(state, stop) }, SettleVision: state.settleVisionProjection, RestoreEscalation: func() { cloudAgentRestoreEscalationSwitches(state) },
		StopEvent: func(stop pi.CheckpointModelStop) {
			state.event(commit.runID, "model_step_stop", runops.StopReasonEventPayload(stop.Step, stop.TaskID, stop.Reason, stop.Kind, stop.Disposition, agentruntime.StepStopFacts{TerminalEventSeen: stop.TerminalEventSeen, StopReasonPresent: stop.StopReasonPresent, StreamDoneSeen: stop.StreamDoneSeen}, stop.TextBytes, stop.ReasoningBytes, stop.CallCount))
		},
		Anchor: func() { s.recordCloudAgentTokenAnchorWithRepository(store, commit.userID, state) }, Acknowledge: func(taskID, entryID string) {
			state.PiAssistantCheckpointTaskID, state.PiAssistantCheckpointEntryID, state.ActiveTaskID = taskID, entryID, ""
		},
	})
	commit.publishAssistantText = publish
	return err
}

// piPublishCheckpointMessages 让过程说明（final=false）与消息检查点同事务提交：前端订阅事件时不会出现
// "有消息行但没有事件"或反之的中间态。
func piPublishCheckpointMessages(current *model.CloudAgentExecution, state *cloudAgentRuntime, commit *piCheckpointCommit) error {
	events := pi.CheckpointEvents(commit.input, commit.runID, commit.message, commit.assistantText, commit.reasoningText, commit.publishAssistantText)
	for _, event := range events {
		var payload map[string]any
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		state.event(commit.runID, event.Kind, payload)
	}
	if len(events) > 0 {
		return cloudAgentSave(current, state)
	}
	return nil
}

// Pi validates arguments before invoking the Canvas tool. Its local error must
// close an already admitted call, but cannot stand in for a successful side
// effect. Only Go's persisted preflight rejection authorizes this settlement.
func piSettleLocallyRejectedTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, raw json.RawMessage) {
	facts := pi.LocalRejectionFacts{BatchTaskID: state.PiToolBatchTaskID, CallIndex: state.CallIndex, CallCount: len(state.Calls)}
	if state.CallIndex < 0 || state.CallIndex >= len(state.Calls) {
		return
	}
	call := state.Calls[state.CallIndex]
	admission, ok := cloudAgentAdmissionFor(state, state.CallIndex)
	facts.CallID, facts.CallName, facts.AdmissionFound, facts.Allowed, facts.AdmissionCallID = call.ID, call.Function.Name, ok, admission.Allowed, admission.CallID
	pi.SettleLocalRejection(raw, facts, func() { cloudAgentRecordToolResult(run, state, call, nil, cloudAgentAdmissionError(admission)) })
}
