package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	agentcapability "yingce/backend/internal/agent/capability"
	"yingce/backend/internal/agent/pi"
	agentread "yingce/backend/internal/agent/read"
	"yingce/backend/internal/agent/sessiontools"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PiToolBatchRequest = pi.ToolBatchRequest
type piToolBatchRequest struct {
	TaskID string           `json:"taskId"`
	Calls  []cloudAgentCall `json:"calls"`
}

func piRuntimeCalls(calls []pi.WorkerCall) []cloudAgentCall {
	if calls == nil {
		return nil
	}
	out := make([]cloudAgentCall, len(calls))
	for i, call := range calls {
		out[i].ID, out[i].Type, out[i].ThoughtSignature = call.ID, call.Type, call.ThoughtSignature
		out[i].Function.Name, out[i].Function.Arguments = call.Function.Name, call.Function.Arguments
	}
	return out
}
func piWorkerCalls(calls []cloudAgentCall) []pi.WorkerCall {
	if calls == nil {
		return nil
	}
	out := make([]pi.WorkerCall, len(calls))
	for i, call := range calls {
		out[i].ID, out[i].Type, out[i].ThoughtSignature = call.ID, call.Type, call.ThoughtSignature
		out[i].Function.Name, out[i].Function.Arguments = call.Function.Name, call.Function.Arguments
	}
	return out
}

type PiToolReceipt = pi.ToolReceipt

type piBatchHost struct {
	service              *Host
	userID, runID, owner string
	batch                piToolBatchRequest
	run                  *model.CloudAgentExecution
	state                cloudAgentRuntime
}

func (h *piBatchHost) Open() (bool, error) {
	run, err := h.service.piAgentLeasedRun(h.userID, h.runID, h.owner)
	if err != nil {
		if _, terminal := h.service.piTerminalRunAfterLeaseFailure(h.userID, h.runID, h.owner); terminal {
			return false, nil
		}
		return false, err
	}
	if cloudAgentRunTerminal(run.Status) {
		return false, nil
	}
	h.run = run
	h.state, err = h.service.piToolBatchState(run, h.batch.Calls)
	return err == nil, err
}
func (h *piBatchHost) NormalizeTaskID() bool {
	h.batch.TaskID = strings.TrimSpace(h.batch.TaskID)
	return h.batch.TaskID != ""
}
func (h *piBatchHost) Replayed() bool {
	return h.state.PiToolBatchTaskID == h.batch.TaskID && piSameCalls(h.state.Calls, h.batch.Calls)
}
func (h *piBatchHost) LegacyReplay() bool {
	return h.state.PiToolBatchTaskID == "" && h.state.LastStepTaskID == h.batch.TaskID && len(h.state.Calls) > 0 && piSameCalls(h.state.Calls, h.batch.Calls)
}
func (h *piBatchHost) BindLegacy() error { h.state.PiToolBatchTaskID = h.batch.TaskID; return nil }
func (h *piBatchHost) Busy() bool {
	return h.state.ActiveTaskID != "" || h.state.CallIndex < len(h.state.Calls) || h.run.Status != "running"
}
func (h *piBatchHost) Admit() (string, error) {
	return h.service.piAdmitToolBatchEnvelope(h.userID, &h.state, h.batch)
}
func (h *piBatchHost) Install(text string) error {
	installPiToolBatch(h.runID, &h.state, h.batch, text)
	return nil
}
func (h *piBatchHost) Save() error {
	return h.service.repo.MutateCloudAgent(h.userID, h.runID, h.run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return cloudAgentSave(current, &h.state)
	})
}
func (s *Host) PiToolBatch(userID, runID, owner string, batch PiToolBatchRequest) error {
	return pi.SubmitToolBatch(&piBatchHost{service: s, userID: userID, runID: runID, owner: owner, batch: piToolBatchRequest{TaskID: batch.TaskID, Calls: piRuntimeCalls(batch.Calls)}})
}
func (s *Host) piToolBatchState(run *model.CloudAgentExecution, calls []cloudAgentCall) (cloudAgentRuntime, error) {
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

type piToolRoundHost struct {
	service *Host
	userID  string
	state   *cloudAgentRuntime
}

func (h piToolRoundHost) Limits() (int, error) {
	limits, err := h.service.cloudAgentStepLimits()
	if err != nil {
		return 0, err
	}
	h.state.CallLimits = limits.CallLimits
	return h.state.callLimits().ToolCallsPerStep, nil
}
func (h piToolRoundHost) ValidateEnvelope(raw json.RawMessage) error {
	var calls []cloudAgentCall
	if err := json.Unmarshal(raw, &calls); err != nil {
		return err
	}
	return validatePiToolBatchEnvelope(calls)
}
func (h piToolRoundHost) ReadResult(taskID string) (string, json.RawMessage, error) {
	task, err := h.service.repo.TaskForUser(h.userID, taskID)
	if err != nil {
		return "", nil, err
	}
	return string(task.Status), json.RawMessage(task.ResultJSON), nil
}
func (s *Host) piAdmitToolBatchEnvelope(userID string, state *cloudAgentRuntime, batch piToolBatchRequest) (string, error) {
	raw, err := json.Marshal(batch.Calls)
	if err != nil {
		return "", err
	}
	retry := cloudAgentStopRetryView(state)
	text, _, err := pi.AdmitToolRound(piToolRoundHost{s, userID, state}, pi.ToolRoundFacts{TaskID: batch.TaskID, LastTaskID: state.LastStepTaskID, NativeSkills: state.SkillRuntimeMode == cloudAgentSkillRuntimeNative, StopRetry: *retry}, raw)
	return text, err
}
func installPiToolBatch(runID string, state *cloudAgentRuntime, batch piToolBatchRequest, text string) {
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
	a, err := json.Marshal(left)
	if err != nil {
		return false
	}
	b, err := json.Marshal(right)
	return err == nil && pi.SameCalls(a, b)
}

type piToolAdvanceHost struct {
	service              *Host
	userID, runID, owner string
	run                  *model.CloudAgentExecution
	state                cloudAgentRuntime
}

func (h *piToolAdvanceHost) Open(callID string) (pi.ToolAdvanceFacts, error) {
	run, state, err := h.service.piToolAdvanceRun(h.userID, h.runID, h.owner)
	if err != nil {
		return pi.ToolAdvanceFacts{}, err
	}
	h.run, h.state = run, state
	batch := state.MediaBatch
	return pi.ToolAdvanceFacts{BatchTaskID: state.PiToolBatchTaskID, ContainsCall: piToolBatchContainsCall(state.Calls, callID), Terminal: cloudAgentRunTerminal(run.Status), CurrentCall: state.CallIndex >= 0 && state.CallIndex < len(state.Calls) && state.Calls[state.CallIndex].ID == callID, ApprovalPending: run.Status == "waiting_approval" && state.Approval != nil && state.Approval.Decision == "", BatchPending: batch.Active() && batch.CallID == callID}, nil
}
func (h *piToolAdvanceHost) Receipt(taskID, callID string) *PiToolReceipt {
	return piToolReceipt(&h.state, taskID, callID)
}
func (h *piToolAdvanceHost) ResumeBatch() error {
	if err := h.service.verifyAgentCapabilityDirectory(&h.state); err != nil {
		return h.service.stopIncompatibleAgentDirectory(h.run, &h.state, err)
	}
	h.service.startCloudAgentMediaBatchRunner(h.userID, h.runID)
	return nil
}
func (h *piToolAdvanceHost) Execute() error {
	if cloudAgentLegacyBlockingMedia(&h.state) {
		return h.service.executeCloudAgentMediaCall(h.run, &h.state, h.state.Calls[h.state.CallIndex])
	}
	return h.service.executeCloudAgentToolCall(h.run, &h.state)
}
func (h *piToolAdvanceHost) Result(taskID, callID string) (*PiToolReceipt, error) {
	return h.service.piToolAdvanceResult(h.userID, h.runID, taskID, callID)
}
func (s *Host) PiToolAdvance(userID, runID, owner, taskID, callID string) (*PiToolReceipt, error) {
	return pi.AdvanceTool(&piToolAdvanceHost{service: s, userID: userID, runID: runID, owner: owner}, taskID, callID)
}
func (s *Host) piToolAdvanceRun(userID, runID, owner string) (*model.CloudAgentExecution, cloudAgentRuntime, error) {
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
func (s *Host) piToolAdvanceResult(userID, runID, taskID, callID string) (*PiToolReceipt, error) {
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
	raw, err := json.Marshal(state.Canonical.Messages)
	if err != nil {
		return nil
	}
	events := make([]pi.ReceiptEvent, 0, len(state.Events))
	for _, event := range state.Events {
		payload, err := json.Marshal(event.Payload)
		if err != nil {
			return nil
		}
		events = append(events, pi.ReceiptEvent{Kind: event.Type, Payload: payload})
	}
	return pi.FindToolReceipt(raw, events, state.PiToolBatchTaskID, taskID, callID)
}
func piToolBatchContainsCall(calls []cloudAgentCall, callID string) bool {
	raw, err := json.Marshal(calls)
	return err == nil && pi.BatchContainsCall(raw, callID)
}
func piToolAssistantBatchIndex(messages []map[string]any, callID string) int {
	raw, err := json.Marshal(messages)
	if err != nil {
		return -1
	}
	return pi.AssistantBatchIndex(raw, callID)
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
	fields, err := cloudAgentDecodeEventPayload(payload)
	if err != nil {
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
	host.state.ServerSnapshotHashes = agentread.RecordDirectorRead(host.state.ServerSnapshotHashes, map[string]any{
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
func (s *Host) cloudAgentRefreshToolLoadout(run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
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
	if call.Function.Name == canvasruntime.DirectorTool {
		arguments, err := agentread.DirectorCallWithRead(state.ServerSnapshotHashes, call.Function.Arguments)
		if errors.Is(err, agentread.ErrDirectorRereadRequired) {
			return call, cloudAgentFieldError("target", "reread_required", cloudAgentRereadTargetMessage)
		}
		if err != nil {
			return call, err
		}
		call.Function.Arguments = arguments
		return call, nil
	}
	return canvasruntime.CallWithServerToken(call, state.ServerSnapshotHashes)
}

func cloudAgentDirectorRun(run *model.CloudAgentExecution, state *cloudAgentRuntime) (runops.DirectorRun, error) {
	if run == nil || state == nil {
		return runops.DirectorRun{}, runops.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return runops.DirectorRun{}, err
	}
	return runops.DirectorRunForExecution(run.UserID, run.ID, run.CanvasID, run.Status, run.Revision, raw), nil
}

func (s *Host) executeCloudAgentToolCall(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	return runops.ExecuteWithEditLease(runops.NewLeaseAttempt(runops.LeaseAttemptPorts{
		Presence: func() {
			if run != nil && state != nil && state.CallIndex >= 0 && state.CallIndex < len(state.Calls) && (run.Status == "running" || run.Status == "queued") {
				s.publishCloudAgentToolPresence(run, state, state.Calls[state.CallIndex])
			}
		},
		GuardedWrite: func() bool {
			return run != nil && state != nil && state.CallIndex >= 0 && state.CallIndex < len(state.Calls) && canvasruntime.WriteCall(state.Calls[state.CallIndex])
		},
		Attempt: func() error { return s.executeCloudAgentToolCallAttempt(run, state) },
		EditLease: func(err error) bool {
			var lease *repository.CanvasEditLeaseError
			return errors.As(err, &lease)
		},
		Snapshot: func() (func(error) error, error) {
			baseline := *state
			encoded, err := json.Marshal(state)
			if err != nil {
				return nil, err
			}
			call := state.Calls[state.CallIndex]
			return func(cause error) error {
				var lease *repository.CanvasEditLeaseError
				if !errors.As(cause, &lease) {
					return cause
				}
				restored := cloudAgentRuntime{RuntimeRunID: baseline.RuntimeRunID, StepLimits: baseline.StepLimits, EventSeqBase: baseline.EventSeqBase, readCacheExecution: baseline.readCacheExecution}
				if err := json.Unmarshal(encoded, &restored); err != nil {
					return err
				}
				restored.Request.ReadOnlyProfile = baseline.Request.ReadOnlyProfile
				restored.Request.PrewarmItems = baseline.Request.PrewarmItems
				err := s.persistCloudAgentLeaseRejection(run, &restored, call, lease)
				if err == nil {
					*state = restored
				}
				return err
			}, nil
		},
	}))
}

func (s *Host) persistCloudAgentLeaseRejection(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, lease *repository.CanvasEditLeaseError) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		cloudAgentRecordToolResult(current, state, call, nil, lease)
		return cloudAgentSave(current, state)
	})
}
func (s *Host) executeCloudAgentToolCallAttempt(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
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
		PreviewPending:   runops.DirectorPreviewPending(state.DirectorPreview, call),
		ApprovalPending:  approval != nil && approval.Decision == "",
		ApprovalMismatch: approval != nil && approval.Decision != "" && approval.CallHash != "" && approval.CallHash != canvasruntime.ApprovalCallHash(call),
		Allowed:          cloudAgentRunAllowsTool(state, call.Function.Name),
	}, sessiontools.AttemptPorts[cloudAgentCall]{
		Call: call, Invalid: func() error { return s.failCloudAgent(run, state, "Agent 工具调用状态无效，本轮已停止") },
		Legacy: func(c cloudAgentCall) error {
			return s.recordStoryboardResult(run, state, c, nil, cloudAgentFieldError("tool", "retired", "旧分镜工具已退役；请使用 storyboard 的 read/write_rows/update 等 action。"))
		},
		Denied: func(c cloudAgentCall) error {
			return s.recordCloudAgentToolReceipt(run, state, c, nil, cloudAgentAdmissionError(admission))
		},
		Check:   func(c cloudAgentCall) error { return s.checkRegisteredAgentToolBeforeDispatch(run, state, c) },
		Receipt: func(c cloudAgentCall, err error) error { return s.recordCloudAgentToolReceipt(run, state, c, nil, err) },
		Preview: func(c cloudAgentCall) error {
			directorRun, err := cloudAgentDirectorRun(run, state)
			if err != nil {
				return err
			}
			return runops.AdvanceExecutionDirectorPreview(s.AgentCanvasDirector, directorRun, c)
		},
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
func (s *Host) startGenerateBatchRunnerAfterDispatch(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, dispatchErr error) {
	if dispatchErr == nil && state.MediaBatch.Active() && state.MediaBatch.CallID == call.ID {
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
	return call.Function.Name == "canvas" && cloudAgentRunReadOnly(state) && canvasruntime.WriteCall(call)
}
func cloudAgentCanvasCommandDestructiveCall(call cloudAgentCall) bool {
	return call.Function.Name == "canvas" && cloudAgentCanvasCommandDestructive(call)
}
func cloudAgentPrepareExecutionCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) (cloudAgentCall, error) {
	return sessiontools.PrepareCall(call, allowed, canvasruntime.WriteCall(call), sessiontools.PreparePorts[cloudAgentCall]{
		Resolve: func(c cloudAgentCall) (cloudAgentCall, error) {
			return cloudAgentResolveWorkflowIDs(run.UserID, run.ID, state, c)
		},
		Remember: func(c cloudAgentCall) { state.Calls[state.CallIndex] = c },
		Inject:   func(c cloudAgentCall) (cloudAgentCall, error) { return cloudAgentCallWithServerToken(state, c) },
	})
}

func cloudAgentAdmissionFor(state *cloudAgentRuntime, index int) (canvasruntime.CloudAgentCallAdmission, bool) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentAdmissionFor(view, index)
}
func cloudAgentArgumentFeedback(state *cloudAgentRuntime, call cloudAgentCall, detail map[string]any) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentArgumentFeedback(view, call, detail)
}
func cloudAgentCallPermitted(state *cloudAgentRuntime, call cloudAgentCall) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentCallPermitted(view, call)
}
func cloudAgentInvalidateReadCache(state *cloudAgentRuntime) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentInvalidateReadCache(view)
}
func cloudAgentNextAdvertisedToolNames(state *cloudAgentRuntime) []string {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentNextAdvertisedToolNames(view)
}
func cloudAgentPreflightBatch(state *cloudAgentRuntime, calls []cloudAgentCall) []canvasruntime.CloudAgentCallAdmission {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentPreflightBatch(view, calls)
}
func cloudAgentReceiptForAgentWithState(state *cloudAgentRuntime, toolName string, result any, err error) any {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReceiptForAgentWithState(view, toolName, result, err)
}
func cloudAgentRecordToolResult(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, result any, err error) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentRecordToolResult(run, view, call, result, err)
}
func cloudAgentToolResult(runID string, state *cloudAgentRuntime, call cloudAgentCall, result any, err error) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolResult(runID, view, call, result, err)
}

func (s *Host) executeCloudAgentMediaCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if cloudAgentLegacyBlockingMedia(state) {
		return s.completeCloudAgentLegacyMediaCall(run, state, call)
	}
	req, plan, err := s.prepareCloudAgentMedia(run, state, call)
	if err != nil {
		return s.cloudAgentMediaError(run, state, "admission", false, false, err)
	}
	return s.enqueueCloudAgentTask(run, state, req, plan)
}
func (s *Host) completeCloudAgentLegacyMediaCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || s.AgentMedia == nil {
		return mediaflow.ErrUnavailable
	}
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return err
	}
	return s.AgentMedia.CompleteLegacy(snapshot, call)
}
func (s *Host) cloudAgentMediaError(run *model.CloudAgentExecution, state *cloudAgentRuntime, phase string, submitted, terminal bool, cause error) error {
	var lease *repository.CanvasEditLeaseError
	if errors.As(cause, &lease) {
		return cause
	}
	if s == nil || s.AgentMedia == nil {
		return mediaflow.ErrUnavailable
	}
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return err
	}
	return s.AgentMedia.RecordFailure(snapshot, phase, submitted, terminal, cause)
}
func cloudAgentCallHasResult(state *cloudAgentRuntime, callID string) bool {
	for index := len(state.Canonical.Messages) - 1; index >= 0; index-- {
		message := state.Canonical.Messages[index]
		if stringField(message, "role") == "tool" && stringField(message, "tool_call_id") == callID {
			return true
		}
	}
	return false
}

func cloudAgentLegacyBlockingMedia(state *cloudAgentRuntime) bool {
	if state == nil || state.CallIndex < 0 || state.CallIndex >= len(state.Calls) {
		return false
	}
	call := state.Calls[state.CallIndex]
	return mediaflow.LegacyBlocking(state.MediaTaskID, len(state.PendingGenerations), call, cloudAgentCallHasResult(state, call.ID))
}
func (s *Host) routeCloudAgentToolCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
	return runops.RouteTool(call, canvasToolRouteScope(state, allowed), runops.ToolRoutePorts{
		Receipt:       func(err error) error { return s.recordCloudAgentToolReceipt(run, state, call, nil, err) },
		Storyboard:    func() error { return s.executeCloudAgentStoryboard(run, state, call) },
		WriteApproval: func() error { return s.requestCloudAgentWriteApproval(run, state, call) },
		PlanApproval: func(preview agentadapter.MutationPreview) error {
			return s.requestCloudAgentPlanApproval(run, state, call, preview)
		},
		MediaBatch: func() error { return s.advanceCloudAgentMediaBatchControl(run, state, call) },
		Media:      func() error { return s.executeCloudAgentMediaCall(run, state, call) },
		DirectorPreview: func() error {
			directorRun, err := cloudAgentDirectorRun(run, state)
			if err != nil {
				return err
			}
			return runops.StartExecutionDirectorPreview(s.AgentCanvasDirector, directorRun, state.PiToolBatchTaskID, state.Step, call, canvasruntime.DirectorPreviewTimeout())
		},
		Checkpoint: func(allowed bool) error { return s.checkpointCloudAgentToolCall(run, state, call, allowed) },
	})
}
func canvasToolRouteScope(state *cloudAgentRuntime, allowed bool) runops.ToolRouteScope {
	scope := runops.ToolRouteScope{Allowed: allowed, ReadOnly: cloudAgentRunReadOnly(state), PlanReadOnly: state.Request.ReadOnlyProfile,
		HasApproval: state.Approval != nil, PermissionMode: state.Request.PermissionMode, PlanItems: len(state.Plan)}
	if state.Approval != nil {
		scope.ApprovalDecision = state.Approval.Decision
	}
	return scope
}
func (s *Host) requestCloudAgentPlanApproval(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, preview agentadapter.MutationPreview) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		raw, err := json.Marshal(state)
		if err != nil {
			return err
		}
		transition, err := runops.RequestPlanApproval(raw, run.ID, state.Step, state.CallIndex, call, preview)
		if err != nil {
			return err
		}
		if err = cloudAgentApplyCheckpointChanges(state, transition.Changes); err != nil {
			return err
		}
		current.Status = transition.Status
		state.event(run.ID, transition.Event.Kind, canvasReadPortObject(transition.Event.Payload))
		return cloudAgentSave(current, state)
	})
}
