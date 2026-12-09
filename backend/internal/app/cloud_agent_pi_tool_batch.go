package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	agentcapability "yingce/backend/internal/agent/capability"
	"yingce/backend/internal/agent/sessiontools"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PiToolBatchRequest struct {
	TaskID string           `json:"taskId"`
	Calls  []cloudAgentCall `json:"calls"`
}
type PiToolReceipt struct {
	Suspended   bool            `json:"suspended,omitempty"`
	OperationID string          `json:"operationId,omitempty"`
	CallID      string          `json:"callId"`
	Pending     bool            `json:"pending"`
	Result      json.RawMessage `json:"result,omitempty"`
	IsError     bool            `json:"isError,omitempty"`
	Terminated  bool            `json:"terminated,omitempty"`
}

func (s *Service) PiToolBatch(userID, runID, owner string, batch PiToolBatchRequest) error {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		if _, terminal := s.piTerminalRunAfterLeaseFailure(userID, runID, owner); terminal {
			return nil
		}
		return err
	}
	if cloudAgentRunTerminal(run.Status) {
		return nil
	}
	state, err := s.piToolBatchState(run, batch.Calls)
	if err != nil {
		return err
	}
	batch.TaskID = strings.TrimSpace(batch.TaskID)
	if batch.TaskID == "" {
		return kernel.BadAuthRequest("Pi 工具调用批次缺少模型步骤 ID")
	}
	if state.PiToolBatchTaskID == batch.TaskID && piSameCalls(state.Calls, batch.Calls) {
		return nil
	}
	if state.PiToolBatchTaskID == "" && state.LastStepTaskID == batch.TaskID && len(state.Calls) > 0 && piSameCalls(state.Calls, batch.Calls) {
		state.PiToolBatchTaskID = batch.TaskID
		return s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			return cloudAgentSave(current, &state)
		})
	}
	if state.ActiveTaskID != "" || state.CallIndex < len(state.Calls) || run.Status != "running" {
		return kernel.Forbidden("Agent 尚有未完成的模型或工具步骤")
	}
	text, err := s.piAdmitToolBatchEnvelope(userID, &state, batch)
	if err != nil {
		return err
	}
	installPiToolBatch(runID, &state, batch, text)
	return s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return cloudAgentSave(current, &state)
	})
}
func (s *Service) piToolBatchState(run *model.CloudAgentExecution, calls []cloudAgentCall) (cloudAgentRuntime, error) {
	state, err := cloudAgentDecode(run)
	if err != nil {
		return state, err
	}
	if err := s.authorizeRegisteredAgentRun(run, &state); err != nil {
		return state, err
	}
	if state.SkillRuntimeMode == cloudAgentSkillRuntimeNative {
		for _, call := range calls {
			if call.Function.Name == "read" {
				return state, kernel.Forbidden("native Skill read does not use a canvas tool batch")
			}
		}
	}
	return state, nil
}
func (s *Service) piAdmitToolBatchEnvelope(userID string, state *cloudAgentRuntime, batch PiToolBatchRequest) (string, error) {
	limits, err := s.cloudAgentStepLimits()
	if err != nil {
		return "", err
	}
	state.CallLimits = limits.CallLimits
	if err := validatePiToolBatchEnvelope(batch.Calls); err != nil || len(batch.Calls) == 0 {
		return "", kernel.BadAuthRequest("Pi 工具调用批次无效")
	}
	if len(batch.Calls) > state.callLimits().ToolCallsPerStep {
		return "", kernel.BadAuthRequest(fmt.Sprintf("单步工具调用数量 %d 超过后台配置上限 %d", len(batch.Calls), state.callLimits().ToolCallsPerStep))
	}
	if state.LastStepTaskID != batch.TaskID {
		return "", kernel.Forbidden("Pi 工具批次与模型步骤不匹配")
	}
	modelTask, err := s.repo.TaskForUser(userID, batch.TaskID)
	if err != nil {
		return "", err
	}
	if modelTask.Status != model.TaskStatusSucceeded {
		return "", kernel.Forbidden("Pi 模型步骤未成功")
	}
	var modelOutput struct {
		Text           string           `json:"text"`
		ToolCalls      []cloudAgentCall `json:"toolCalls"`
		Legacy         []cloudAgentCall `json:"tool_calls"`
		StopReasonKind string           `json:"stopReasonKind"`
	}
	if err := json.Unmarshal([]byte(modelTask.ResultJSON), &modelOutput); err != nil {
		return "", err
	}
	stopKind := strings.TrimSpace(modelOutput.StopReasonKind)
	if stopKind == "" {
		stopKind = cloudAgentStopKindUnknown
	}
	if cloudAgentStepStopDisposition(state, stopKind) != cloudAgentStepDispositionAccept {
		return "", kernel.Forbidden("模型终止原因不允许执行工具")
	}
	expected := modelOutput.ToolCalls
	if len(expected) == 0 {
		expected = modelOutput.Legacy
	}
	if len(expected) > state.callLimits().ToolCallsPerStep {
		return "", kernel.BadAuthRequest(fmt.Sprintf("模型回复包含 %d 个工具调用，超过后台配置上限 %d", len(expected), state.callLimits().ToolCallsPerStep))
	}
	if state.SkillRuntimeMode == cloudAgentSkillRuntimeNative {
		canvasCalls := make([]cloudAgentCall, 0, len(expected))
		for _, call := range expected {
			if call.Function.Name != "read" {
				canvasCalls = append(canvasCalls, call)
			}
		}
		expected = canvasCalls
	}
	if !piSameCalls(expected, batch.Calls) {
		return "", kernel.Forbidden("Pi 工具批次与模型结果不一致")
	}
	return modelOutput.Text, nil
}
func installPiToolBatch(runID string, state *cloudAgentRuntime, batch PiToolBatchRequest, text string) {
	recordedObservations := state.cloudAgentRecordImageObservations(text, len(batch.Calls) > 0)
	state.cloudAgentSyncVisualAnchor()
	if recordedObservations > 0 {
		state.event(runID, "context_transition", map[string]any{
			"kind": "image_observation", "reason": "vision_ledger",
			"text":         fmt.Sprintf("视觉账本：记下 %d 张图片的观察", recordedObservations),
			"observations": recordedObservations, "pendingImages": len(state.PendingImageObservations),
		})
	}
	state.Calls = batch.Calls
	state.PiToolBatchTaskID = batch.TaskID
	state.PiToolBatchAssistantEntryID = ""
	if state.PiAssistantCheckpointTaskID == batch.TaskID {
		state.PiToolBatchAssistantEntryID = state.PiAssistantCheckpointEntryID
	}
	state.CallIndex = 0
	state.CallAdmissions = cloudAgentPreflightBatch(state, batch.Calls)
	state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "assistant", "content": "", "tool_calls": batch.Calls})
}
func piSameCalls(left, right []cloudAgentCall) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index].ID != right[index].ID || left[index].Function.Name != right[index].Function.Name {
			return false
		}
		if !piSameToolArguments(left[index].Function.Arguments, right[index].Function.Arguments) {
			return false
		}
	}
	return true
}
func (s *Service) PiToolAdvance(userID, runID, owner, taskID, callID string) (*PiToolReceipt, error) {
	run, state, err := s.piToolAdvanceRun(userID, runID, owner)
	if err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || state.PiToolBatchTaskID != taskID {
		return nil, kernel.Forbidden("Pi 工具调用不属于当前模型步骤")
	}
	if !piToolBatchContainsCall(state.Calls, callID) {
		return nil, kernel.Forbidden("Pi 工具调用顺序或标识无效")
	}
	if receipt := piToolReceipt(&state, taskID, callID); receipt != nil {
		receipt.Terminated = cloudAgentRunTerminal(run.Status)
		return receipt, nil
	}
	if cloudAgentRunTerminal(run.Status) {
		return &PiToolReceipt{CallID: callID, Terminated: true}, nil
	}
	if state.CallIndex >= len(state.Calls) || state.Calls[state.CallIndex].ID != callID {
		return nil, kernel.Forbidden("Pi 工具调用顺序或标识无效")
	}
	if run.Status == "waiting_approval" && state.Approval != nil && state.Approval.Decision == "" {
		return &PiToolReceipt{CallID: callID, Pending: true}, nil
	}
	if batch := state.MediaBatch; batch.active() && batch.CallID == callID {
		if err := s.verifyAgentCapabilityDirectory(&state); err != nil {
			return nil, s.stopIncompatibleAgentDirectory(run, &state, err)
		}
		s.startCloudAgentMediaBatchRunner(userID, runID)
		return &PiToolReceipt{CallID: callID, Pending: true}, nil
	}
	var advanceErr error
	if cloudAgentLegacyBlockingMedia(&state) {
		advanceErr = s.executeCloudAgentMediaCall(run, &state, state.Calls[state.CallIndex])
	} else {
		advanceErr = s.executeCloudAgentToolCall(run, &state)
	}
	if advanceErr != nil {
		return nil, advanceErr
	}
	return s.piToolAdvanceResult(userID, runID, taskID, callID)
}
func (s *Service) piToolAdvanceRun(userID, runID, owner string) (*model.CloudAgentExecution, cloudAgentRuntime, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		terminalRun, terminal := s.piTerminalRunAfterLeaseFailure(userID, runID, owner)
		if !terminal {
			return nil, cloudAgentRuntime{}, err
		}
		run = terminalRun
	}
	if settled, err := s.settleCloudAgentGenerationsAndReload(run); err != nil {
		return nil, cloudAgentRuntime{}, err
	} else if settled != nil {
		run = settled
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, cloudAgentRuntime{}, err
	}
	return run, state, nil
}
func (s *Service) piToolAdvanceResult(userID, runID, taskID, callID string) (*PiToolReceipt, error) {
	latest, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return nil, err
	}
	if cloudAgentRunTerminal(latest.Status) {
		s.publishCloudAgentIdle(userID, runID, latest.CanvasID)
	}
	updated, err := cloudAgentDecode(latest)
	if err != nil {
		return nil, err
	}
	if receipt := piToolReceipt(&updated, taskID, callID); receipt != nil {
		receipt.Terminated = cloudAgentRunTerminal(latest.Status)
		return receipt, nil
	}
	if cloudAgentRunTerminal(latest.Status) {
		return &PiToolReceipt{CallID: callID, Terminated: true}, nil
	}
	if latest.WaitKind == cloudAgentLegacyGenerationsWaitKind {
		return &PiToolReceipt{CallID: callID, Pending: true, Suspended: true}, nil
	}
	return &PiToolReceipt{CallID: callID, Pending: true}, nil
}
func piToolReceipt(state *cloudAgentRuntime, taskID, callID string) *PiToolReceipt {
	if state.PiToolBatchTaskID != taskID {
		return nil
	}
	batchIndex := piToolAssistantBatchIndex(state.Canonical.Messages, callID)
	if batchIndex < 0 {
		return nil
	}
	for index := batchIndex + 1; index < len(state.Canonical.Messages); index++ {
		message := state.Canonical.Messages[index]
		if stringField(message, "role") != "tool" || stringField(message, "tool_call_id") != callID {
			continue
		}
		receipt := &PiToolReceipt{CallID: callID, Result: json.RawMessage(stringField(message, "content"))}
		for eventIndex := len(state.Events) - 1; eventIndex >= 0; eventIndex-- {
			event := state.Events[eventIndex]
			eventTaskID := stringField(event.Payload, "taskId")
			if stringField(event.Payload, "callId") == callID && (eventTaskID == "" || eventTaskID == taskID) {
				receipt.IsError = event.Type == "tool_failed"
				break
			}
		}
		return receipt
	}
	return nil
}
func piToolBatchContainsCall(calls []cloudAgentCall, callID string) bool {
	for _, call := range calls {
		if call.ID == callID {
			return true
		}
	}
	return false
}
func piToolAssistantBatchIndex(messages []map[string]any, callID string) int {
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if stringField(message, "role") != "assistant" {
			continue
		}
		encoded, err := json.Marshal(message["tool_calls"])
		if err != nil {
			continue
		}
		var calls []cloudAgentCall
		if json.Unmarshal(encoded, &calls) != nil {
			continue
		}
		if piToolBatchContainsCall(calls, callID) {
			return index
		}
	}
	return -1
}
func cloudAgentToolState(state *cloudAgentRuntime) (*canvasruntime.ToolState, func()) {
	if state == nil {
		return nil, func() {}
	}
	view := &canvasruntime.ToolState{Request: cloudAgentToolRequest(state.Request)}
	host := &cloudAgentToolHost{state: state, view: view}
	host.refresh()
	view.Host = host
	return view, host.writeback
}

type cloudAgentToolHost struct {
	state *cloudAgentRuntime
	view  *canvasruntime.ToolState
}

var _ canvasruntime.ToolHost = (*cloudAgentToolHost)(nil)

func (host *cloudAgentToolHost) refresh() {
	state, view := host.state, host.view
	view.Canonical = state.Canonical
	view.Capabilities = nil
	if state.Capabilities != nil {
		view.Capabilities = &canvasruntime.ToolCapabilities{
			DirectoryVersion: state.Capabilities.DirectoryVersion,
			Tools:            state.Capabilities.Tools,
		}
	}
	view.ActivatedToolCategories = state.ActivatedToolCategories
	view.ActiveTaskID = state.ActiveTaskID
	view.AdvertisedToolNames = state.AdvertisedToolNames
	view.CallAdmissions = state.CallAdmissions
	view.CallIndex = state.CallIndex
	view.Calls = state.Calls
	view.DisclosureVersion = state.DisclosureVersion
	view.EnvironmentConflicts = state.EnvironmentConflicts
	view.PiToolBatchTaskID = state.PiToolBatchTaskID
	view.SelectedToolCategory = state.SelectedToolCategory
	view.ServerSnapshotHashes = state.ServerSnapshotHashes
	view.ToolReadResults = state.ToolReadResults
	view.ToolReadReplays = state.ToolReadReplays
	view.ToolRepairs = state.ToolRepairs
	view.ToolScope = state.ToolScope
	view.VisionRequestTail = state.VisionRequestTail
}
func (host *cloudAgentToolHost) writeback() {
	state, view := host.state, host.view
	state.Canonical = view.Canonical
	if view.Capabilities == nil {
		state.Capabilities = nil
	} else {
		if state.Capabilities == nil {
			state.Capabilities = &agentcapability.Snapshot{}
		}
		state.Capabilities.DirectoryVersion = view.Capabilities.DirectoryVersion
		state.Capabilities.Tools = view.Capabilities.Tools
	}
	state.ActivatedToolCategories = view.ActivatedToolCategories
	state.ActiveTaskID = view.ActiveTaskID
	state.AdvertisedToolNames = view.AdvertisedToolNames
	state.CallAdmissions = view.CallAdmissions
	state.CallIndex = view.CallIndex
	state.Calls = view.Calls
	state.DisclosureVersion = view.DisclosureVersion
	state.EnvironmentConflicts = view.EnvironmentConflicts
	state.PiToolBatchTaskID = view.PiToolBatchTaskID
	state.SelectedToolCategory = view.SelectedToolCategory
	state.ServerSnapshotHashes = view.ServerSnapshotHashes
	state.ToolReadResults = view.ToolReadResults
	state.ToolReadReplays = view.ToolReadReplays
	state.ToolRepairs = view.ToolRepairs
	state.ToolScope = view.ToolScope
	state.VisionRequestTail = view.VisionRequestTail
	if view.ClearApproval {
		state.Approval = nil
	}
}
func (host *cloudAgentToolHost) beforeEffect() func() {
	host.writeback()
	return host.refresh
}
func (host *cloudAgentToolHost) Event(runID, kind string, payload json.RawMessage) {
	defer host.beforeEffect()()
	var fields map[string]any
	if err := json.Unmarshal(payload, &fields); err != nil {
		panic(err) // Runtime event payloads must already be valid JSON.
	}
	host.state.event(runID, kind, fields)
}
func (host *cloudAgentToolHost) WithReadBudget() canvasruntime.ToolReadBudget {
	defer host.beforeEffect()()
	budget := host.state.readBudget()
	return canvasruntime.ToolReadBudget{
		ReadCallsUsed: budget.ReadCallsUsed, ReadCallsLimit: budget.ReadCallsLimit,
		ReadCallsRemaining: budget.ReadCallsRemaining,
	}
}
func (host *cloudAgentToolHost) FlushPendingImages() {
	defer host.beforeEffect()()
	cloudAgentFlushPendingImages(host.state)
}
func (host *cloudAgentToolHost) StageImageInspection(inspection canvasruntime.ToolImageInspection) {
	defer host.beforeEffect()()
	var receipt, summary map[string]any
	if err := json.Unmarshal(inspection.Receipt, &receipt); err != nil {
		panic(err)
	}
	if len(inspection.Summary) > 0 {
		if err := json.Unmarshal(inspection.Summary, &summary); err != nil {
			panic(err)
		}
	}
	cloudAgentStageImageInspection(host.state, cloudAgentImageInspection{
		Receipt: receipt, Summary: summary, ImageURL: inspection.ImageURL,
		ResourceSHA: inspection.ResourceSHA, CacheKey: inspection.CacheKey,
	})
}
func (host *cloudAgentToolHost) DescribeImageBatch(updateStagedReceipt bool) canvasruntime.ToolImageBatch {
	defer host.beforeEffect()()
	receipt := map[string]any{}
	cloudAgentDescribeImageBatch(host.state, receipt)
	if updateStagedReceipt && len(host.state.PendingImageInspections) > 0 {
		last := host.state.PendingImageInspections[len(host.state.PendingImageInspections)-1].Receipt
		for key, value := range receipt {
			last[key] = value
		}
	}
	var batch canvasruntime.ToolImageBatch
	for _, image := range creationMaps(receipt["batchImages"]) {
		batch.Images = append(batch.Images, canvasruntime.ToolBatchImage{
			NodeID: stringValue(image["nodeId"]), Title: stringValue(image["title"]),
		})
	}
	batch.Note = stringValue(receipt["batchNote"])
	return batch
}
func (host *cloudAgentToolHost) DropInterjections(runID, reason string) bool {
	defer host.beforeEffect()()
	return cloudAgentDropInterjections(runID, reason, host.state)
}
func (host *cloudAgentToolHost) RecordDirectorRead(fields canvasruntime.ToolDirectorRead) {
	defer host.beforeEffect()()
	cloudAgentRecordDirectorRead(host.state, map[string]any{
		"sceneId": fields.SceneID, "sceneHash": fields.SceneHash, "nodeId": fields.NodeID,
	})
}
func (host *cloudAgentToolHost) RunAllowsTool(name string) bool {
	defer host.beforeEffect()()
	return cloudAgentRunAllowsTool(host.state, name)
}
func (host *cloudAgentToolHost) RunReadOnly() bool {
	defer host.beforeEffect()()
	return cloudAgentRunReadOnly(host.state)
}
func (s *Service) cloudAgentRefreshToolLoadout(run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessiontools.ErrUnavailable
	}
	return sessiontools.Refresh(sessiontools.LoadoutPorts{
		Snapshot: func(row *model.CloudAgentExecution) (sessiontools.Loadout, error) {
			state, err := cloudAgentDecode(row)
			if err != nil {
				return sessiontools.Loadout{}, err
			}
			names := cloudAgentNextAdvertisedToolNames(&state)
			return sessiontools.Loadout{Names: names, Advertised: state.AdvertisedToolNames, Save: func(current *model.CloudAgentExecution) error {
				state.AdvertisedToolNames = names
				return cloudAgentSave(current, &state)
			}}, nil
		},
		Mutate: func(row *model.CloudAgentExecution, apply func(*model.CloudAgentExecution) error) error {
			return s.repo.MutateCloudAgent(row.UserID, row.ID, row.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error { return apply(current) })
		},
		Reload:   s.repo.CloudAgent,
		Conflict: func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) },
	}, run)
}

var cloudAgentServerTokenArgKeys = canvasruntime.ServerTokenArgKeys

func cloudAgentCallWithServerToken(state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentCall, error) {
	if state == nil {
		return call, nil
	}
	if call.Function.Name == cloudAgentDirectorTool {
		return cloudAgentDirectorCallWithRead(state, call)
	}
	return canvasruntime.CallWithServerToken(call, state.ServerSnapshotHashes)
}
func (s *Service) executeCloudAgentToolCallAttempt(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if run == nil || state == nil || (run.Status != "running" && run.Status != "queued") {
		return nil
	}
	valid := state.CallIndex >= 0 && state.CallIndex < len(state.Calls)
	var call cloudAgentCall
	if valid {
		call = state.Calls[state.CallIndex]
	}
	admission, hasAdmission := cloudAgentAdmissionFor(state, state.CallIndex)
	approval := state.Approval
	return sessiontools.Execute(sessiontools.Attempt{
		Active: run.Status == "running" || run.Status == "queued", ValidCall: valid,
		Legacy: cloudAgentLegacyStoryboardTool(call.Function.Name), Denied: hasAdmission && !admission.Allowed,
		PreviewPending:   cloudAgentDirectorPreviewPending(state, call),
		ApprovalPending:  approval != nil && approval.Decision == "",
		ApprovalMismatch: approval != nil && approval.Decision != "" && approval.CallHash != "" && approval.CallHash != cloudAgentApprovalCallHash(call),
		Allowed:          cloudAgentRunAllowsTool(state, call.Function.Name),
	}, sessiontools.AttemptPorts[cloudAgentCall]{
		Call: call, Invalid: func() error { return s.failCloudAgent(run, state, "Agent 工具调用状态无效，本轮已停止") },
		Legacy: func(c cloudAgentCall) error {
			return s.recordStoryboardResult(run, state, c, nil, cloudAgentFieldError("tool", "retired", "旧分镜工具已退役；请使用 storyboard 的 read/write_rows/update 等 action。"))
		},
		Denied: func(c cloudAgentCall) error {
			return s.recordCloudAgentToolReceipt(run, state, c, nil, cloudAgentAdmissionError(admission))
		},
		Check:    func(c cloudAgentCall) error { return s.checkRegisteredAgentToolBeforeDispatch(run, state, c) },
		Receipt:  func(c cloudAgentCall, err error) error { return s.recordCloudAgentToolReceipt(run, state, c, nil, err) },
		Preview:  func(c cloudAgentCall) error { return s.advanceCloudAgentDirectorPreview(run, state, c) },
		Remember: func(c cloudAgentCall) { state.Calls[state.CallIndex] = c },
		Terminate: func() error {
			return s.terminateCloudAgent(run, "审批内容与待执行操作不一致，本轮已停止")
		},
		Prepare: func(c cloudAgentCall, allowed bool) (cloudAgentCall, error) {
			return cloudAgentPrepareExecutionCall(run, state, c, allowed)
		},
		Dispatch: func(c cloudAgentCall, allowed bool) error {
			return s.dispatchRegisteredAgentTool(run, state, c, allowed)
		},
		AfterCommit: func(c cloudAgentCall, err error) { s.startGenerateBatchRunnerAfterDispatch(run, state, c, err) },
	})
}
func (s *Service) startGenerateBatchRunnerAfterDispatch(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, dispatchErr error) {
	if dispatchErr == nil && state.MediaBatch.active() && state.MediaBatch.CallID == call.ID {
		s.startCloudAgentMediaBatchRunner(run.UserID, run.ID)
	}
}
func cloudAgentRunReadOnly(state *cloudAgentRuntime) bool {
	if state == nil {
		return false
	}
	if state.Capabilities != nil {
		return state.Capabilities.ReadOnly
	}
	return state.Request.ReadOnlyProfile
}
func cloudAgentReadOnlyCanvasWrite(state *cloudAgentRuntime, call cloudAgentCall) bool {
	return call.Function.Name == "canvas" && cloudAgentRunReadOnly(state) && cloudAgentWriteCall(call)
}
func cloudAgentCanvasCommandDestructiveCall(call cloudAgentCall) bool {
	return call.Function.Name == "canvas" && cloudAgentCanvasCommandDestructive(call)
}
func cloudAgentPrepareExecutionCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) (cloudAgentCall, error) {
	return sessiontools.PrepareCall(call, allowed, cloudAgentWriteCall(call), sessiontools.PreparePorts[cloudAgentCall]{
		Resolve: func(c cloudAgentCall) (cloudAgentCall, error) {
			return cloudAgentResolveWorkflowIDs(run.UserID, run.ID, state, c)
		},
		Remember: func(c cloudAgentCall) { state.Calls[state.CallIndex] = c },
		Inject:   func(c cloudAgentCall) (cloudAgentCall, error) { return cloudAgentCallWithServerToken(state, c) },
	})
}
