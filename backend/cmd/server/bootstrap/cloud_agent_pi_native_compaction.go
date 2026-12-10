package bootstrap

import (
	"encoding/json"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var (
	errPiNativePreparationInvalid  = pi.ErrPreparationInvalid
	errPiNativePreparationTooLarge = pi.ErrPreparationTooLarge
)

// The expanded preparation and model call receipts survive worker loss. Node
// supplies only boundary metadata; Go rebuilds message bodies from the Pi tree.
type cloudAgentPiNativeCompaction = pi.NativeCompaction

type cloudAgentPiNativeCall = pi.NativeCall

type piNativePreparationFileOps = pi.PreparationFileOps

type piNativePreparationMetadata = pi.PreparationMetadata

type piNativePreparation = pi.NativePreparation

type piNativePreparationSettings = pi.NativePreparationSettings

func cloudAgentNativeUsageMatches(sent, stored json.RawMessage) bool {
	return pi.NativeUsageMatches(sent, stored)
}

func cloudAgentPrepareNativeCompaction(raw json.RawMessage, tokens int, source *cloudAgentPiCompactionSource, branch []cloudAgentPiCompactionEntry) (*cloudAgentPiNativeCompaction, error) {
	sourceRaw, err := json.Marshal(source)
	if err != nil {
		return nil, err
	}
	native, err := pi.PrepareNativeCompaction(raw, tokens, sourceRaw, branch)
	if err != nil {
		return nil, err
	}
	var prep pi.NativePreparation
	if err = json.Unmarshal(native.Preparation, &prep); err != nil {
		return nil, err
	}
	index, err := cloudAgentNativeCompactionKeptIndex(piNativePreparationMetadata{FirstKeptEntryID: prep.FirstKeptEntryID}, source, branch)
	if err != nil {
		return nil, err
	}
	source.FirstKeptEntryID, source.FirstKeptIndex = prep.FirstKeptEntryID, index
	return native, nil
}

func cloudAgentNativeCompactionView(c *cloudAgentContextCompaction) (*PiContextCompactionView, error) {
	if c == nil {
		return nil, pi.ErrOwnerUnavailable
	}
	return pi.NativeCompactionView(*piCompactionBoundary(c), c.PiNative)
}

type PiNativeCompactionModelRequest = pi.NativeModelRequest

type PiNativeCompactionModelView = pi.NativeModelView

func (s *Host) piNativeCompactionRun(userID, runID, owner, operationID string) (*model.CloudAgentExecution, cloudAgentRuntime, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		return nil, cloudAgentRuntime{}, err
	}
	if cloudAgentRunTerminal(run.Status) {
		return nil, cloudAgentRuntime{}, kernel.Forbidden("Agent 运行已结束")
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, state, err
	}
	c := state.ContextCompaction
	if c == nil || c.PiOperationID != operationID || c.PiNative == nil {
		return nil, state, kernel.NotFound("Pi 原生压缩操作不存在")
	}
	session, _, err := s.repo.CloudAgentPiSession(userID, run.ConversationID)
	if err != nil {
		return nil, state, err
	}
	if err := pi.ValidateNativeSession(piCompactionSession(session), *piCompactionBoundary(c), runID); err != nil {
		return nil, state, err
	}
	return run, state, nil
}

func nativeCompactionCallIDs(prep piNativePreparation) []string { return pi.NativeCallIDs(prep) }

func (s *Host) PiNativeContextCompactionModel(userID, runID, owner, operationID string, input PiNativeCompactionModelRequest) (*PiNativeCompactionModelView, error) {
	run, state, err := s.piNativeCompactionRun(userID, runID, owner, operationID)
	if err != nil {
		return nil, err
	}
	native := state.ContextCompaction.PiNative
	return pi.ExecuteNativeModel(native, input, pi.NativeModelPorts{Read: s.piNativeTaskReader(userID), Enqueue: func(request pi.NativeModelRequest, fingerprint string) (pi.NativeCall, error) {
		return s.piEnqueueNativeCompactionCall(run, &state, native, request, fingerprint)
	}})
}

func validatePiNativeCompactionModelRequest(prep piNativePreparation, native *cloudAgentPiNativeCompaction, input PiNativeCompactionModelRequest) error {
	return pi.ValidateNativeModelRequest(prep, native, input)
}

// piEnqueueNativeCompactionCall records and enqueues a new native summary
// sub-call, and returns the call with the task ID set by the enqueue.
func (s *Host) piEnqueueNativeCompactionCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, native *cloudAgentPiNativeCompaction, input PiNativeCompactionModelRequest, fingerprint string) (cloudAgentPiNativeCall, error) {
	// Only one active task at a time; a restart replays completed calls before
	// advancing to the next native split-turn call.
	if err := pi.CheckNativeCallsIdle(native, s.piNativeTaskReader(run.UserID)); err != nil {
		return cloudAgentPiNativeCall{}, err
	}
	native.ActiveCall = input.CallID
	native.Calls[input.CallID] = cloudAgentPiNativeCall{Fingerprint: fingerprint}
	taskInput := map[string]any{"mode": "text", "prompt": input.Prompt,
		"agentRequests": map[string]any{"canonical": map[string]any{"systemPrompt": input.SystemPrompt,
			"messages": []map[string]any{{"role": "user", "content": input.Prompt}}, "tools": []any{}, "toolChoice": "auto"}},
		"config": map[string]any{"channelId": state.Request.ChannelID, "channelModelKey": state.Request.ChannelModelKey,
			"model": kernel.FirstNonEmpty(state.Request.ChannelModelKey, state.Request.Model), "systemPrompt": input.SystemPrompt},
		"textOptions": map[string]any{"stream": false, "thinking": false, "maxOutputTokens": input.MaxTokens}}
	req := CreateTaskRequest{ProjectID: agentTaskProjectID(state.Request), Type: "canvas_text", Operation: cloudAgentContextCompactionOperation,
		Prompt: input.Prompt, Model: state.Request.Model, LogicalModelID: state.Request.LogicalModelID, Input: taskInput}
	if err := s.enqueueCloudAgentTask(run, state, req, nil); err != nil {
		return cloudAgentPiNativeCall{}, err
	}
	return native.Calls[input.CallID], nil
}

type PiNativeCompactionComplete = pi.NativeComplete

func nativeSummaryText(task *model.Task) (string, error) {
	return pi.NativeSummaryText(piNativeTaskView(task))
}
func piNativeTaskView(task *model.Task) pi.NativeTask {
	return pi.NativeTask{ID: task.ID, Status: string(task.Status), Result: json.RawMessage(task.ResultJSON)}
}
func (s *Host) piNativeTaskReader(userID string) func(string) (pi.NativeTask, error) {
	return func(id string) (pi.NativeTask, error) {
		task, err := s.repo.TaskForUser(userID, id)
		if err != nil {
			return pi.NativeTask{}, err
		}
		return piNativeTaskView(task), nil
	}
}

func nativeFileSuffix(prep piNativePreparation) string { return pi.NativeFileSuffix(prep) }

func (s *Host) PiFinishNativeContextCompaction(userID, runID, owner, operationID string, input PiNativeCompactionComplete) (*PiContextCompactionView, error) {
	run, state, err := s.piNativeCompactionRun(userID, runID, owner, operationID)
	if err != nil {
		return nil, err
	}
	c := state.ContextCompaction
	err = pi.FinishNative(c.PiNative, input, pi.NativeFinishPorts{Read: s.piNativeTaskReader(userID), Checkpoint: func(prep pi.NativePreparation, result pi.NativeSummaries, request pi.NativeComplete) (agentcontext.Checkpoint, string, string, error) {
		return piNativeCompactionCheckpoint(&state, prep, result.Texts, result.Failed, request)
	}, Save: func() error {
		c.Status = "ready"
		return s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			return cloudAgentSave(current, &state)
		})
	}})
	if err != nil {
		return nil, err
	}
	return cloudAgentNativeCompactionView(c)
}

// piCollectNativeSummaries reads every native summary sub-call in order. A
// fallback request may stop at the first missing call once one has failed.
func (s *Host) piCollectNativeSummaries(userID string, prep piNativePreparation, native *cloudAgentPiNativeCompaction, input PiNativeCompactionComplete) (map[string]string, bool, map[string]float64, error) {
	result, err := pi.CollectNativeSummaries(prep, native, input, s.piNativeTaskReader(userID))
	return result.Texts, result.Failed, result.Usage, err
}

func piAddNativeSummaryUsage(usage map[string]float64, task *model.Task) {
	pi.AddNativeSummaryUsage(usage, json.RawMessage(task.ResultJSON))
}

// piNativeCompactionCheckpoint builds the bounded checkpoint and its mode: the
// verified native summary, or the server fallback when a sub-call failed.
func piNativeCompactionCheckpoint(state *cloudAgentRuntime, prep piNativePreparation, texts map[string]string, failed bool, input PiNativeCompactionComplete) (agentcontext.Checkpoint, string, string, error) {
	return pi.BuildNativeCheckpoint(prep, texts, failed, input, state.ContextCompaction.TurnCount, state.CreativeAnchor.UserPrompt, pi.NativeCheckpointPorts{Fallback: func() agentcontext.Checkpoint { return cloudAgentFallbackCheckpoint(state) }, Bound: cloudAgentBoundCheckpoint})
}
