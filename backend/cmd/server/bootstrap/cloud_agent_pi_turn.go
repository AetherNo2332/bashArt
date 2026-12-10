package bootstrap

import (
	"encoding/json"
	"errors"
	"strings"
	"yingce/backend/internal/agent/pi"
	agentvision "yingce/backend/internal/agent/vision"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	commandplan "yingce/backend/internal/canvascommand/plan"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

type PiTurnDecision = pi.TurnDecision
type piNoToolTurnOutput struct {
	Text              string           `json:"text"`
	Reasoning         string           `json:"reasoning"`
	ToolCalls         []cloudAgentCall `json:"toolCalls"`
	LegacyCalls       []cloudAgentCall `json:"tool_calls"`
	StopReasonKind    string           `json:"stopReasonKind"`
	StopReason        string           `json:"stopReason"`
	TerminalEventSeen bool             `json:"terminalEventSeen"`
	StopReasonPresent bool             `json:"stopReasonPresent"`
	StreamDoneSeen    bool             `json:"streamDoneSeen"`
}

func (s *Host) piNoToolTurnResult(userID, taskID string) (piNoToolTurnOutput, string, error) {
	var result piNoToolTurnOutput
	task, err := s.repo.TaskForUser(userID, taskID)
	if err != nil {
		return result, "", err
	}
	if task.Status != model.TaskStatusSucceeded {
		return result, "", kernel.BadAuthRequest("模型步骤尚未成功")
	}
	if err := json.Unmarshal([]byte(task.ResultJSON), &result); err != nil {
		return result, "", err
	}
	stopKind := strings.TrimSpace(result.StopReasonKind)
	if stopKind == "" {
		stopKind = normalizeCloudAgentStopReason(result.StopReason)
	}
	return result, stopKind, nil
}
func (s *Host) PiNoToolTurn(userID, runID, owner, taskID string) (*PiTurnDecision, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		var terminal bool
		run, terminal = s.piTerminalRunAfterLeaseFailure(userID, runID, owner)
		if !terminal {
			return nil, err
		}
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}
	if cloudAgentRunTerminal(run.Status) {
		return &PiTurnDecision{Status: run.Status}, nil
	}
	limits, err := s.cloudAgentStepLimits()
	if err != nil {
		return nil, err
	}
	state.CallLimits = limits.CallLimits
	if replay, err := pi.AdmitNoToolTurn(pi.NoToolTurnFacts{Status: run.Status, RecordedTaskID: state.PiNoToolTaskID, RecordedNudge: state.PiNoToolNudge, ActiveTaskID: state.ActiveTaskID, PendingCalls: state.CallIndex < len(state.Calls), LastTaskID: state.LastStepTaskID}, taskID); err != nil || replay != nil {
		return replay, err
	}
	result, stopKind, err := s.piNoToolTurnResult(userID, taskID)
	if err != nil {
		return nil, err
	}
	callCount := max(len(result.ToolCalls), len(result.LegacyCalls))
	if err := pi.ValidateNoToolResult(callCount, cloudAgentStepStopDisposition(&state, stopKind)); err != nil {
		return nil, err
	}
	decision := &PiTurnDecision{}
	err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		value, err := pi.CompleteNoToolTurn(piCompletionHost{service: s, current: current, runID: runID, taskID: taskID, state: &state, result: result, stopKind: stopKind, callCount: callCount}, cloudAgentStepStopDisposition(&state, stopKind))
		*decision = value
		return err
	})
	if err == nil && cloudAgentRunTerminal(decision.Status) {
		s.publishCloudAgentIdle(userID, runID, state.Request.CanvasID)
	}
	return decision, err
}

type piCompletionHost struct {
	service       *Host
	current       *model.CloudAgentExecution
	runID, taskID string
	state         *cloudAgentRuntime
	result        piNoToolTurnOutput
	stopKind      string
	callCount     int
}

func (h piCompletionHost) RecordStop() error {
	h.state.event(h.runID, "model_step_stop", cloudAgentStopReasonPayload(h.state.Step, h.taskID, h.result.StopReason, h.stopKind, cloudAgentStepStopDisposition(h.state, h.stopKind), cloudAgentStepStopFacts{TerminalEventSeen: h.result.TerminalEventSeen, StopReasonPresent: h.result.StopReasonPresent, StreamDoneSeen: h.result.StreamDoneSeen}, len(h.result.Text), len(h.result.Reasoning), h.callCount))
	return nil
}
func (h piCompletionHost) Retry() (PiTurnDecision, error) {
	h.state.PiNoToolTaskID = h.taskID
	h.state.PiNoToolNudge = "上一模型步骤因输出长度限制被截断；本次已关闭思考并使用可用输出预算重试。请完整处理尚未完成的用户请求，不要重复本轮已经成功的画布操作。"
	cloudAgentEscalateTruncatedStep(h.runID, h.state)
	return PiTurnDecision{Status: "continue", Nudge: h.state.PiNoToolNudge}, h.Save()
}
func (h piCompletionHost) FailStop() (PiTurnDecision, error) {
	message := cloudAgentStepStopFailureMessage(h.stopKind)
	h.current.Status = "failed"
	h.current.FailureMessage = kernel.TruncateRunes(message, 1000)
	h.state.PiNoToolTaskID = h.taskID
	h.state.PiNoToolNudge = ""
	cloudAgentDropInterjections(h.runID, "本轮已结束："+kernel.TruncateRunes(message, 120), h.state)
	h.state.event(h.runID, "run_failed", map[string]any{"text": message, "reason": cloudAgentStepStopFailureReason(h.stopKind), "stopReason": h.result.StopReason, "stopReasonKind": h.stopKind})
	return PiTurnDecision{Status: "failed"}, h.Save()
}
func (h piCompletionHost) AppendAssistant() (cloudAgentCompletionBlock, error) {
	h.state.Canonical.Messages = append(h.state.Canonical.Messages, map[string]any{"role": "assistant", "content": h.result.Text})
	h.state.PiNoToolTaskID = h.taskID
	completion := cloudAgentBlockTruncatedCompletion(cloudAgentEvaluateCompletion(h.state), h.result.StopReasonKind)
	h.state.event(h.runID, "assistant_message", map[string]any{"messageId": h.taskID, "text": h.result.Text, "final": completion.Final})
	return completion, nil
}
func (h piCompletionHost) Observe() error {
	h.state.cloudAgentRecordImageObservations(h.result.Text, false)
	h.state.cloudAgentSyncVisualAnchor()
	return nil
}
func (h piCompletionHost) Complete() error       { h.current.Status = "completed"; return nil }
func (h piCompletionHost) BudgetExhausted() bool { return cloudAgentStepBudgetExhausted(h.state) }
func (h piCompletionHost) Attempt() int          { return h.state.CompletionNudgeAttempt }
func (h piCompletionHost) NoteBlocked(fingerprint string) (int, bool) {
	return cloudAgentNoteCompletionBlocked(h.state, fingerprint)
}
func (h piCompletionHost) FailBlocked(completion cloudAgentCompletionBlock) error {
	return cloudAgentFailBlockedCompletion(h.current, h.state, h.runID, completion)
}
func (h piCompletionHost) Nudge(completion cloudAgentCompletionBlock) (string, error) {
	cloudAgentCompletionBlockedNudge(h.runID, h.state, completion)
	last := h.state.Canonical.Messages[len(h.state.Canonical.Messages)-1]
	h.state.PiNoToolNudge = stringField(last, "content")
	return h.state.PiNoToolNudge, nil
}
func (h piCompletionHost) Save() error { return cloudAgentSave(h.current, h.state) }

func piModelStepFingerprint(request piModelStepRequest) (string, error) {
	encoded, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	return cloudAgentTextDigest(string(encoded)), nil
}
func (s *Host) PiFailModelStep(userID, runID, owner, taskID string) error {
	_, err := s.PiFailModelStepResult(userID, runID, owner, taskID)
	return err
}
func (s *Host) PiFailModelStepResult(userID, runID, owner, taskID string) (*PiTurnDecision, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		var terminal bool
		run, terminal = s.piTerminalRunAfterLeaseFailure(userID, runID, owner)
		if !terminal {
			return nil, err
		}
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}
	task, err := s.repo.TaskForUser(userID, taskID)
	if err != nil {
		return nil, err
	}
	if replay, err := pi.AdmitFailure(pi.FailureAdmission{Status: run.Status, ActiveTaskID: state.ActiveTaskID, FailureTaskID: state.PiModelFailureTaskID, FailureNudge: state.PiModelFailureNudge, FailureMessage: run.FailureMessage, TaskID: taskID, TaskStatus: string(task.Status), TaskError: task.Error, ContextOverflow: piModelTaskContextOverflow(task)}); err != nil || replay != nil {
		return replay, err
	}
	if cloudAgentStepTimedOut(task) {
		return &PiTurnDecision{Status: "failed"}, s.failCloudAgentStepTimeout(run, &state, task)
	}
	decision := &PiTurnDecision{}
	err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		value, err := pi.CommitModelFailure(piFailureCommitHost{current: current, state: &state, runID: runID, taskID: taskID, task: task})
		*decision = value
		return err
	})
	return decision, err
}

type piFailureCommitHost struct {
	current       *model.CloudAgentExecution
	state         *cloudAgentRuntime
	runID, taskID string
	task          *model.Task
}

func (h piFailureCommitHost) RestoreRetry() (pi.FailureRetry, error) {
	cloudAgentRestoreEscalationSwitches(h.state)
	return pi.FailureRetry{EmptyNudged: h.state.EmptyOutputNudged, EmptyEscalated: h.state.EmptyOutputEscalated, StallRetried: h.state.StreamStallRetried, ForceThinkingOff: h.state.ForceThinkingOff, BoostOutput: h.state.BoostStepOutputBudget}, nil
}
func (h piFailureCommitHost) Facts() pi.FailureFacts {
	return pi.FailureFacts{ContextOverflow: piModelTaskContextOverflow(h.task), TruncatedArguments: cloudAgentTruncatedToolArguments(h.task), EmptyOutput: cloudAgentEmptyModelOutput(h.task), StreamStalled: cloudAgentStreamStalled(h.task), TruncatedNudge: pi.AssistantText(cloudAgentRuntimeMessage(cloudAgentRuntimeContext{Kind: cloudAgentContextTruncatedArguments})["content"]), EmptyNudge: pi.AssistantText(cloudAgentRuntimeMessage(cloudAgentRuntimeContext{Kind: cloudAgentContextEmptyOutput})["content"]), StallNudge: pi.AssistantText(cloudAgentRuntimeMessage(cloudAgentRuntimeContext{Kind: cloudAgentContextStreamStalled})["content"])}
}
func (h piFailureCommitHost) Recover(retry pi.FailureRetry, decision PiTurnDecision, clearActive bool) error {
	checkpoint, err := piStateCheckpoint(h.state)
	if err != nil {
		return err
	}
	next, err := pi.ApplyFailureRecovery(checkpoint, h.taskID, retry, decision, clearActive)
	if err != nil {
		return err
	}
	fields := []piCheckpointField{
		piCheckpointTarget("emptyOutputNudged", &h.state.EmptyOutputNudged), piCheckpointTarget("emptyOutputEscalated", &h.state.EmptyOutputEscalated),
		piCheckpointTarget("streamStallRetried", &h.state.StreamStallRetried), piCheckpointTarget("forceThinkingOff", &h.state.ForceThinkingOff),
		piCheckpointTarget("boostStepOutputBudget", &h.state.BoostStepOutputBudget), piCheckpointTarget("piModelFailureTaskId", &h.state.PiModelFailureTaskID),
		piCheckpointTarget("piModelFailureNudge", &h.state.PiModelFailureNudge),
	}
	if decision.Status == "continue" {
		fields = append(fields, piCheckpointTarget("calls", &h.state.Calls), piCheckpointTarget("callIndex", &h.state.CallIndex))
		if clearActive {
			fields = append(fields, piCheckpointTarget("activeTaskId", &h.state.ActiveTaskID), piCheckpointTarget("piModelStepFingerprint", &h.state.PiModelStepFingerprint))
		}
	}
	if err := piAdoptCheckpoint(next, fields...); err != nil {
		return err
	}
	if decision.Status == "continue" {
		h.state.event(h.runID, "model_failure_recovered", map[string]any{"text": decision.Nudge, "reason": decision.Reason, "taskId": h.taskID})
	}
	return nil
}
func (h piFailureCommitHost) Fail() error {
	h.current.Status = "failed"
	text, reason := cloudAgentModelFailure(h.task)
	h.current.FailureMessage = kernel.TruncateRunes(text, 1000)
	cloudAgentDropInterjections(h.runID, "本轮已结束："+kernel.TruncateRunes(text, 120), h.state)
	h.state.event(h.runID, "run_failed", map[string]any{"text": text, "reason": reason, "taskId": h.taskID})
	return nil
}
func (h piFailureCommitHost) Save() error { return cloudAgentSave(h.current, h.state) }
func piModelTaskContextOverflow(task *model.Task) bool {
	if task == nil {
		return false
	}
	return pi.ModelTaskContextOverflow(string(task.Status), task.Error)
}
func (s *Host) PiModelStepAck(userID, runID, owner, taskID string) error {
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
	state, err := cloudAgentDecode(run)
	if err != nil {
		return err
	}
	if state.ActiveTaskID == "" {
		return nil
	}
	if state.ActiveTaskID != taskID {
		return kernel.Forbidden("模型任务与当前 Pi 步骤不匹配")
	}
	task, err := s.repo.TaskForUser(userID, taskID)
	if err != nil {
		return err
	}
	if !cloudAgentTaskTerminal(task.Status) {
		return kernel.BadAuthRequest("模型任务尚未结束")
	}
	return s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		s.recordCloudAgentTokenAnchorWithRepository(repo, userID, &state)
		state.ActiveTaskID = ""
		return cloudAgentSave(current, &state)
	})
}
func decodeCloudAgentVisionCache(node map[string]any) (*cloudAgentVisionCache, bool) {
	raw, err := json.Marshal(node)
	if err != nil {
		return nil, false
	}
	raw, ok := mediaflow.DecodeVisionCache(raw)
	if !ok {
		return nil, false
	}
	var cache cloudAgentVisionCache
	if json.Unmarshal(raw, &cache) != nil {
		return nil, false
	}
	return &cache, true
}
func (s *Host) persistCloudAgentVisionCache(repo *repository.Repository, userID, canvasID string, inspection cloudAgentImageInspection, policy platform.RuntimePolicySetting) error {
	if s == nil || s.AgentMediaForStore == nil {
		return mediaflow.ErrUnavailable
	}
	runtime, err := s.AgentMediaForStore(repo)
	if err != nil {
		return err
	}
	if runtime == nil {
		return mediaflow.ErrUnavailable
	}
	receipt, err := json.Marshal(inspection.Receipt)
	if err != nil {
		return err
	}
	summary, err := json.Marshal(inspection.Summary)
	if err != nil {
		return err
	}
	return runtime.PersistVisionCache(userID, canvasID, mediaflow.Inspection{Receipt: receipt, Summary: summary, ResourceSHA: inspection.ResourceSHA})
}

var errCloudAgentImageInspectionBudget = mediaflow.ErrInspectionBudget

const cloudAgentImageInspectionBudgetMessage = "本轮识图调用已达到安全上限（额度按画布图片节点数动态分配），为避免继续消耗模型额度，本轮已停止。请减少重复识图后重新发起。"

func cloudAgentImageMessageNodeIDs(message map[string]any) []string {
	parts, ok := message["content"].([]any)
	if !ok {
		return nil
	}
	nodes := make([]string, 0, len(parts))
	for _, value := range parts {
		part, _ := value.(map[string]any)
		text := stringField(part, "text")
		index := strings.Index(text, `"nodeId":"`)
		if index < 0 {
			continue
		}
		rest := text[index+len(`"nodeId":"`):]
		end := strings.Index(rest, `"`)
		if end <= 0 {
			continue
		}
		nodeID := rest[:end]
		if nodeID == "" || cloudAgentContainsString(nodes, nodeID) {
			continue
		}
		nodes = append(nodes, nodeID)
	}
	return nodes
}
func (state *cloudAgentRuntime) cloudAgentImageInspectionCalls() int {
	return state.mediaVisionLedger().InspectionCalls()
}
func (state *cloudAgentRuntime) noteCanvasImageAttachment(nodeID, signature string) {
	state.cloudAgentImageObservationFor(nodeID, signature)
	if signature != "" {
		if state.ImageObservationSignatures == nil {
			state.ImageObservationSignatures = map[string]string{}
		}
		state.ImageObservationSignatures[nodeID] = signature
	}
	for index := range state.CreativeAnchor.ReferenceAssets {
		asset := &state.CreativeAnchor.ReferenceAssets[index]
		if asset.NodeID != nodeID {
			continue
		}
		if observation := state.cloudAgentImageObservationFor(nodeID, signature); observation != "" {
			asset.VisualIdentity = "inspected"
			asset.RequiresVisualInspection = false
			asset.ObservationStatus = "observed"
			asset.VisualNote = observation
			continue
		}
		asset.VisualIdentity = "unknown"
		asset.RequiresVisualInspection = true
		asset.ObservationStatus = "unobserved"
		asset.VisualNote = ""
	}
	state.cloudAgentNoteImageDelivery(nodeID)
}
func deliveredImageSHA256(canonical canonicalAgentRequest) map[string]string {
	result, err := agentvision.DeliveredImageSHA256(mediaJSON(canonical.Messages))
	if err != nil {
		panic(err)
	}
	return result
}
func cloudAgentImageContentParts(inspections ...cloudAgentImageInspection) []any {
	return mediaDecode[[]any](agentvision.ContentParts(mediaJSON(inspections)))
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
func cloudAgentLegacyBlockingMedia(state *cloudAgentRuntime) bool {
	if state == nil || state.CallIndex < 0 || state.CallIndex >= len(state.Calls) {
		return false
	}
	call := state.Calls[state.CallIndex]
	return mediaflow.LegacyBlocking(state.MediaTaskID, len(state.PendingGenerations), call, cloudAgentCallHasResult(state, call.ID))
}
func recordTaskWritebackDiagnostic(task *model.Task, nodeID, outcome, reason string, cause error) {
	taskmod.RecordWritebackDiagnostic(task, nodeID, outcome, reason, cause, cloudAgentSafeToolError)
}
func (s *Host) routeCloudAgentToolCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
	return runops.RouteTool(call, canvasToolRouteScope(state, allowed), runops.ToolRoutePorts{
		Receipt:       func(err error) error { return s.recordCloudAgentToolReceipt(run, state, call, nil, err) },
		Storyboard:    func() error { return s.executeCloudAgentStoryboard(run, state, call) },
		WriteApproval: func() error { return s.requestCloudAgentWriteApproval(run, state, call) },
		PlanApproval: func(preview cloudAgentApprovalPreview) error {
			return s.requestCloudAgentPlanApproval(run, state, call, preview)
		},
		MediaBatch:      func() error { return s.advanceCloudAgentMediaBatchControl(run, state, call) },
		Media:           func() error { return s.executeCloudAgentMediaCall(run, state, call) },
		DirectorPreview: func() error { return s.startCloudAgentDirectorPreview(run, state, call) },
		Checkpoint:      func(allowed bool) error { return s.checkpointCloudAgentToolCall(run, state, call, allowed) },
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
func (s *Host) requestCloudAgentPlanApproval(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, preview cloudAgentApprovalPreview) error {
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

type canvasWriteReads struct {
	board, ops, history func(cloudAgentCall) (json.RawMessage, error)
	bind                func(cloudAgentCall, bool) (json.RawMessage, error)
	director            func(cloudAgentCall) (runops.DirectorWriteResult, error)
}

func (p canvasWriteReads) BuildBoard(c cloudAgentCall) (json.RawMessage, error) { return p.board(c) }
func (p canvasWriteReads) Ops(c cloudAgentCall) (json.RawMessage, error)        { return p.ops(c) }
func (p canvasWriteReads) Bind(c cloudAgentCall, bound bool) (json.RawMessage, error) {
	return p.bind(c, bound)
}
func (p canvasWriteReads) History(c cloudAgentCall) (json.RawMessage, error) { return p.history(c) }
func (p canvasWriteReads) Director(c cloudAgentCall) (runops.DirectorWriteResult, error) {
	return p.director(c)
}

type canvasWriteMutations struct {
	arrange, table, character, asset func(cloudAgentCall) (json.RawMessage, error)
	facade                           func(cloudAgentCall) (json.RawMessage, *commandplan.PlanState, error)
}

func (p canvasWriteMutations) Arrange(c cloudAgentCall) (json.RawMessage, error) { return p.arrange(c) }
func (p canvasWriteMutations) Table(c cloudAgentCall) (json.RawMessage, error)   { return p.table(c) }
func (p canvasWriteMutations) Character(c cloudAgentCall) (json.RawMessage, error) {
	return p.character(c)
}
func (p canvasWriteMutations) ShortplayAsset(c cloudAgentCall) (json.RawMessage, error) {
	return p.asset(c)
}
func (p canvasWriteMutations) Facade(c cloudAgentCall) (json.RawMessage, *commandplan.PlanState, error) {
	return p.facade(c)
}

type canvasWriteBinding struct {
	canvasWriteReads
	canvasWriteMutations
}

func canvasWriteJSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func runCloudAgentCanvasWriteTool(tc *cloudAgentToolCheckpoint, repo *repository.Repository, services ...*Host) (outcome cloudAgentToolOutcome, ok bool) {
	run, state, call, policy := tc.run, tc.state, tc.call, tc.policy
	s := firstService(services...)
	models := newCloudAgentNodeModels(s, repo, run.UserID)
	port := canvasWriteBinding{canvasWriteReads: canvasWriteReads{
		board: func(c cloudAgentCall) (json.RawMessage, error) {
			return canvasWriteJSON(s.applyCloudAgentBuildBoard(repo, run.UserID, state.Request.CanvasID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state)))
		},
		ops: func(c cloudAgentCall) (json.RawMessage, error) {
			return canvasWriteJSON(s.applyCloudAgentCanvasWithContext(repo, run.UserID, state.Request.CanvasID, c, policy, &cloudAgentCanvasWriteContext{Ledger: state.CanvasRead, RequireRead: true, Models: models}, cloudAgentCanvasEventRecorder(run.ID, state)))
		},
		bind: func(c cloudAgentCall, bound bool) (json.RawMessage, error) {
			return canvasWriteJSON(s.applyCloudAgentAssetBinding(repo, run.UserID, state.Request.CanvasID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state), bound))
		},
		history: func(c cloudAgentCall) (json.RawMessage, error) {
			return canvasWriteJSON(s.applyCloudAgentHistory(repo, run.UserID, state.Request.CanvasID, run.ID, state, c, policy))
		},
		director: func(c cloudAgentCall) (runops.DirectorWriteResult, error) {
			plan, value, err := s.applyCloudAgentDirectorMutation(repo, run.UserID, state.Request.CanvasID, run.ID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state))
			raw, err := canvasWriteJSON(value, err)
			return runops.DirectorWriteResult{Result: raw, Plan: plan}, err
		},
	}, canvasWriteMutations: canvasWriteMutations{
		arrange: func(c cloudAgentCall) (json.RawMessage, error) {
			return canvasWriteJSON(s.applyCloudAgentArrangeNodes(repo, run.UserID, state.Request.CanvasID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state)))
		},
		table: func(c cloudAgentCall) (json.RawMessage, error) {
			return canvasWriteJSON(s.applyCloudAgentBatchTableMutation(repo, run.UserID, state.Request.CanvasID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state)))
		},
		character: func(c cloudAgentCall) (json.RawMessage, error) {
			return canvasWriteJSON(applyCloudAgentCharacterCreate(s, repo, run.UserID, state.Request.CanvasID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state)))
		},
		asset: func(c cloudAgentCall) (json.RawMessage, error) {
			port, err := agentBusinessRead(s, repo)
			if err != nil {
				return nil, err
			}
			return canvasWriteJSON(applyCloudAgentShortplayAsset(port, run.UserID, state.Request.CanvasID, c))
		},
		facade: func(c cloudAgentCall) (json.RawMessage, *commandplan.PlanState, error) {
			if s == nil {
				return nil, nil, errors.New("canvas service unavailable")
			}
			value, cursor, err := s.runCanvasCommandFacade(run, state, c, repo, policy)
			raw, err := canvasWriteJSON(value, err)
			return raw, cursor, err
		},
	}}
	result, handled := runops.DispatchCanvasWrite(port, runops.CanvasWriteScope{RunID: run.ID, CanvasID: state.Request.CanvasID, ContextBound: state.Context != nil}, call)
	if !handled {
		return cloudAgentToolOutcome{}, false
	}
	if result.ToolError == nil {
		for _, event := range result.Events {
			state.event(event.RunID, event.Kind, canvasReadPortObject(event.Payload))
		}
	}
	var value any
	if len(result.Result) > 0 {
		if err := json.Unmarshal(result.Result, &value); err != nil {
			return cloudAgentToolOutcome{toolErr: err}, true
		}
	}
	return cloudAgentToolOutcome{result: value, toolErr: result.ToolError, canvasPlanState: result.Cursor}, true
}
