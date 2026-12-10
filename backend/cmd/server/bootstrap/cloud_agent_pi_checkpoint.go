package bootstrap

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/pi"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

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

// Checkpoints are read-only projections; adoption names only operation-owned fields.
func piStateCheckpoint(state *cloudAgentRuntime) (agentruntime.Checkpoint, error) {
	raw, err := json.Marshal(state)
	return agentruntime.Checkpoint{Raw: raw}, err
}

type piCheckpointField struct {
	path   string
	decode func(json.RawMessage) (func(), error)
}

func piCheckpointTarget[T any](path string, target *T) piCheckpointField {
	return piCheckpointField{path: path, decode: func(raw json.RawMessage) (func(), error) {
		var value T
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		return func() { *target = value }, nil
	}}
}

func piAdoptCheckpoint(checkpoint agentruntime.Checkpoint, fields ...piCheckpointField) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint.Raw, &root); err != nil {
		return err
	}
	apply := make([]func(), 0, len(fields))
	for _, field := range fields {
		object := root
		parts := strings.Split(field.path, ".")
		for _, part := range parts[:len(parts)-1] {
			var nested map[string]json.RawMessage
			if err := json.Unmarshal(object[part], &nested); err != nil {
				return err
			}
			object = nested
		}
		commit, err := field.decode(object[parts[len(parts)-1]])
		if err != nil {
			return err
		}
		apply = append(apply, commit)
	}
	for _, commit := range apply {
		commit()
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

// piApplyCheckpointToState updates run state for a new checkpoint before its
// transcript row is appended.
func (s *Host) piApplyCheckpointToState(store cloudAgentPiCheckpointStore, current *model.CloudAgentExecution, state *cloudAgentRuntime, commit *piCheckpointCommit) error {
	return pi.ApplyCheckpoint(commit.input, commit.message, state.SkillRuntimeMode == cloudAgentSkillRuntimeNative, pi.CheckpointApplyPorts{
		RecoverOverflow: func() error {
			checkpoint, err := piStateCheckpoint(state)
			if err != nil {
				return err
			}
			next, err := pi.RecoverOverflowCheckpoint(checkpoint, func(id string) (pi.NativeTask, string, error) {
				task, err := store.TaskForUser(commit.userID, id)
				if err != nil {
					return pi.NativeTask{}, "", err
				}
				return piNativeTaskView(task), task.Error, nil
			})
			if err != nil {
				return err
			}
			return piAdoptCheckpoint(next, piCheckpointTarget("activeTaskId", &state.ActiveTaskID), piCheckpointTarget("piModelStepFingerprint", &state.PiModelStepFingerprint))
		},
		SettleRejected: func() { piSettleLocallyRejectedTool(current, state, commit.input.Message) }, NativeSkillRead: func() error { return s.piCheckpointNativeSkillRead(store, current, state, commit) }, ModelTaskOutput: func() error { return s.piCheckpointModelTaskOutput(store, state, commit) },
	})
}

// piCheckpointNativeSkillRead validates a native Skill read result and records
// its success or failure event.
func (s *Host) piCheckpointNativeSkillRead(store cloudAgentPiCheckpointStore, current *model.CloudAgentExecution, state *cloudAgentRuntime, commit *piCheckpointCommit) error {
	return pi.CheckpointNativeRead(commit.input.Message, pi.NativeReadResultPorts{
		Validate: func(result pi.NativeReadResult) error {
			return s.validatePiNativeRawRead(store, commit.userID, state, current.Transcript, result.ToolCallID, result.IsError)
		},
		Resolve: func(callID string, require bool) (pi.NativeReadSelection, error) {
			return pi.NativeReadCheckpointCall(pi.Messages(current.Transcript), callID, func(raw json.RawMessage) (pi.NativeReadSelection, error) {
				return pi.NativeReadFile(piNativeReadSkills(state), raw, require, normalizeNativeSkillReadPath)
			})
		},
		Publish: func(event pi.NativeReadEvent) error {
			payload := map[string]any{"toolName": "read"}
			if event.Selection.Index >= 0 {
				skill := state.Skills[event.Selection.Index]
				payload["skillId"], payload["nativeName"], payload["skillName"] = skill.ID, skill.NativeName, skill.Name
				payload["path"], payload["version"] = event.Selection.Path, kernel.FirstNonEmpty(skill.VersionLabel, skill.Version)
			}
			state.event(commit.runID, event.Kind, payload)
			return nil
		},
	})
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
			state.event(commit.runID, "model_step_stop", cloudAgentStopReasonPayload(stop.Step, stop.TaskID, stop.Reason, stop.Kind, stop.Disposition, cloudAgentStepStopFacts{TerminalEventSeen: stop.TerminalEventSeen, StopReasonPresent: stop.StopReasonPresent, StreamDoneSeen: stop.StreamDoneSeen}, stop.TextBytes, stop.ReasoningBytes, stop.CallCount))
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

func nativeReadCheckpointCall(state *cloudAgentRuntime, transcript []model.CloudAgentMessageRecord, callID string, requireFile bool) (*cloudAgentSkill, string, error) {
	selection, err := pi.NativeReadCheckpointCall(pi.Messages(transcript), callID, func(raw json.RawMessage) (pi.NativeReadSelection, error) {
		return pi.NativeReadFile(piNativeReadSkills(state), raw, requireFile, normalizeNativeSkillReadPath)
	})
	if err != nil || selection.Index < 0 {
		return nil, "", err
	}
	return &state.Skills[selection.Index], selection.Path, nil
}
func piNativeReadSkills(state *cloudAgentRuntime) []pi.NativeSkillReadView {
	values := make([]pi.NativeSkillReadView, 0, len(state.Skills))
	for _, skill := range state.Skills {
		item := pi.NativeSkillReadView{ID: skill.ID, Name: skill.Name, NativeName: skill.NativeName}
		for _, file := range skill.NativeFiles {
			if file.Text {
				item.TextPaths = append(item.TextPaths, file.Path)
			}
		}
		values = append(values, item)
	}
	return values
}

// Resolve only enabled text files from a paired read call. Failed reads may
// checkpoint without publishing the unvalidated model path.
func nativeReadCheckpointFile(state *cloudAgentRuntime, raw json.RawMessage, requireFile bool) (*cloudAgentSkill, string, error) {
	selection, err := pi.NativeReadFile(piNativeReadSkills(state), raw, requireFile, normalizeNativeSkillReadPath)
	if err != nil || selection.Index < 0 {
		return nil, "", err
	}
	return &state.Skills[selection.Index], selection.Path, nil
}

// nativeSkillReadAlias mirrors the worker's unique alias resolution so a
// successful read from a human Skill ID or display name can be checkpointed.
func nativeSkillReadAlias(state *cloudAgentRuntime, requested string) *cloudAgentSkill {
	index := pi.NativeReadAlias(piNativeReadSkills(state), requested)
	if index < 0 {
		return nil
	}
	return &state.Skills[index]
}
