package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agent/sessiontools"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	commandplan "yingce/backend/internal/canvascommand/plan"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider"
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
	h.state.EmptyOutputNudged, h.state.EmptyOutputEscalated, h.state.StreamStallRetried = retry.EmptyNudged, retry.EmptyEscalated, retry.StallRetried
	h.state.ForceThinkingOff, h.state.BoostStepOutputBudget = retry.ForceThinkingOff, retry.BoostOutput
	h.state.PiModelFailureTaskID, h.state.PiModelFailureNudge = h.taskID, decision.Nudge
	if decision.Status != "continue" {
		return nil
	}
	if clearActive {
		h.state.ActiveTaskID, h.state.PiModelStepFingerprint = "", ""
	}
	h.state.Calls, h.state.CallIndex = nil, 0
	h.state.event(h.runID, "model_failure_recovered", map[string]any{"text": decision.Nudge, "reason": decision.Reason, "taskId": h.taskID})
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
func samePiFailure(recorded, taskError string) bool {
	return pi.SameFailure(recorded, taskError)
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

func cloudAgentImageInspectionCacheKey(nodeID, storageKey string, revision int64) string {
	return provider.VisionInspectionCacheKey(nodeID, storageKey, revision)
}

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
func cloudAgentReceiptNodeID(text string) string {
	if receipt := cloudAgentImageReceipt(text); receipt != nil {
		return stringValue(receipt["nodeId"])
	}
	const marker = `{"nodeId":"`
	index := strings.Index(text, marker)
	if index < 0 {
		return ""
	}
	rest := text[index+len(marker):]
	end := strings.Index(rest, `"`)
	if end <= 0 {
		return ""
	}
	return rest[:end]
}
func deliveredImageSHA256(canonical canonicalAgentRequest) map[string]string {
	result := map[string]string{}
	for _, message := range canonical.Messages {
		if stringField(message, "role") != "user" {
			continue
		}
		parts, _ := message["content"].([]any)
		var receipt map[string]any
		for _, raw := range parts {
			part, _ := raw.(map[string]any)
			switch stringField(part, "type") {
			case "text":
				receipt = cloudAgentImageReceipt(stringField(part, "text"))
			case "image_url":
				if nodeID, sha := stringValue(receipt["nodeId"]), stringValue(receipt["sha256"]); nodeID != "" && cloudAgentSHA256(sha) {
					result[nodeID] = sha
				}
				receipt = nil
			}
		}
	}
	return result
}
func cloudAgentImageContentParts(inspections ...cloudAgentImageInspection) []any {
	parts := make([]any, 0, len(inspections)*2)
	for index, inspection := range inspections {
		receipt, err := json.Marshal(inspection.Receipt)
		if err != nil {
			receipt = []byte(`{"nodeId":""}`)
		}
		parts = append(parts,
			map[string]any{"type": "text", "text": provider.VisionImageCaption(index) + string(receipt)},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": inspection.ImageURL}},
		)
	}
	return parts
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
	var preview cloudAgentApprovalPreview
	hasPreview := false
	if call.Function.Name == "plan_update" {
		preview, hasPreview = cloudAgentPlanApprovalPreview(call)
	}
	route := sessiontools.SelectRoute(sessiontools.RouteFacts{
		Allowed: allowed, Name: call.Function.Name,
		DirectorReadOnlyWrite: cloudAgentReadOnlyDirectorWrite(state, call), CanvasReadOnlyWrite: cloudAgentReadOnlyCanvasWrite(state, call),
		Write: cloudAgentWriteCall(call), RequestApproval: state.Request.PermissionMode == "request_approval",
		Destructive: cloudAgentCanvasCommandDestructiveCall(call), HasApproval: state.Approval != nil,
		FirstPlanApproval: call.Function.Name == "plan_update" && cloudAgentPlanRequiresFirstApproval(state, call), PlanPreview: hasPreview,
	})
	switch route {
	case sessiontools.RouteDirectorReadOnly:
		return s.recordCloudAgentToolReceipt(run, state, call, nil, kernel.Forbidden("只读模式下 director 只允许 action=read"))
	case sessiontools.RouteCanvasReadOnly:
		return s.recordCloudAgentToolReceipt(run, state, call, nil, cloudAgentCanvasCommandReadOnlyError(call))
	case sessiontools.RouteStoryboard:
		return s.executeCloudAgentStoryboard(run, state, call)
	case sessiontools.RouteWriteApproval:
		return s.requestCloudAgentWriteApproval(run, state, call)
	case sessiontools.RoutePlanApproval:
		return s.requestCloudAgentPlanApproval(run, state, call, preview)
	default:
		return s.executeCloudAgentAdmittedToolCall(run, state, call, allowed)
	}
}
func (s *Host) executeCloudAgentAdmittedToolCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
	route := sessiontools.AdmittedRoute(sessiontools.RouteFacts{Allowed: allowed, Name: call.Function.Name,
		Approved: state.Approval != nil && state.Approval.Decision == "approve", Write: cloudAgentWriteCall(call),
		DirectorPreview: call.Function.Name == cloudAgentDirectorTool && cloudAgentDirectorPreviewAction(call)})
	switch route {
	case sessiontools.RouteMediaBatch:
		return s.advanceCloudAgentMediaBatchControl(run, state, call)
	case sessiontools.RouteMedia:
		return s.executeCloudAgentMediaCall(run, state, call)
	case sessiontools.RouteDirectorPreview:
		return s.startCloudAgentDirectorPreview(run, state, call)
	default:
		return s.checkpointCloudAgentToolCall(run, state, call, allowed)
	}
}
func (s *Host) requestCloudAgentPlanApproval(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, preview cloudAgentApprovalPreview) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		approvalID := fmt.Sprintf("%s-%d-%d", run.ID, state.Step, state.CallIndex)
		state.Approval = &cloudAgentApproval{ID: approvalID, Call: call, CallHash: cloudAgentApprovalCallHash(call), Preview: preview}
		current.Status = "waiting_approval"
		state.event(run.ID, "approval_requested", map[string]any{"approvalId": approvalID, "toolName": call.Function.Name, "arguments": json.RawMessage(call.Function.Arguments), "preview": preview, "text": preview.Description})
		return cloudAgentSave(current, state)
	})
}
func runCloudAgentCanvasWriteTool(tc *cloudAgentToolCheckpoint, repo *repository.Repository, services ...*Host) (outcome cloudAgentToolOutcome, ok bool) {
	run, state, call, policy := tc.run, tc.state, tc.call, tc.policy
	models := newCloudAgentNodeModels(firstService(services...), repo, run.UserID)
	var result any
	var toolErr error
	var canvasPlanState *commandplan.PlanState
	switch canvasruntime.ClassifyWriteTool(call.Function.Name, cloudAgentWriteCall(call)) {
	case canvasruntime.WriteBuildBoard:
		result, toolErr = firstService(services...).applyCloudAgentBuildBoard(repo, run.UserID, state.Request.CanvasID, call, policy, cloudAgentCanvasEventRecorder(run.ID, state))
	case canvasruntime.WriteOps:
		result, toolErr = firstService(services...).applyCloudAgentCanvasWithContext(repo, run.UserID, state.Request.CanvasID, call, policy, &cloudAgentCanvasWriteContext{Ledger: state.CanvasRead, RequireRead: true, Models: models}, cloudAgentCanvasEventRecorder(run.ID, state))
	case canvasruntime.WriteBind:
		result, toolErr = firstService(services...).applyCloudAgentAssetBinding(repo, run.UserID, state.Request.CanvasID, call, policy, cloudAgentCanvasEventRecorder(run.ID, state), state.Context != nil)
	case canvasruntime.WriteHistory:
		result, toolErr = firstService(services...).applyCloudAgentHistory(repo, run.UserID, state.Request.CanvasID, run.ID, state, call, policy)
	case canvasruntime.WriteDirector:
		var plan *cloudAgentDirectorPlan
		plan, result, toolErr = firstService(services...).applyCloudAgentDirectorMutation(repo, run.UserID, state.Request.CanvasID, run.ID, call, policy, cloudAgentCanvasEventRecorder(run.ID, state))
		if toolErr == nil {
			state.event(run.ID, "director_open", cloudAgentDirectorOpenPayload(state.Request.CanvasID, plan.NodeID, plan.SceneID, plan.ShotID, plan.Args.Action, ""))
		}
	case canvasruntime.WriteArrange:
		result, toolErr = firstService(services...).applyCloudAgentArrangeNodes(repo, run.UserID, state.Request.CanvasID, call, policy, cloudAgentCanvasEventRecorder(run.ID, state))
	case canvasruntime.WriteTable:
		result, toolErr = firstService(services...).applyCloudAgentBatchTableMutation(repo, run.UserID, state.Request.CanvasID, call, policy, cloudAgentCanvasEventRecorder(run.ID, state))
	case canvasruntime.WriteCharacter:
		result, toolErr = applyCloudAgentCharacterCreate(firstService(services...), repo, run.UserID, state.Request.CanvasID, call, policy, cloudAgentCanvasEventRecorder(run.ID, state))
	case canvasruntime.WriteShortplayAsset:
		result, toolErr = firstService(services...).applyCloudAgentShortplayAsset(repo, run.UserID, state.Request.CanvasID, call, policy, shortplayDomainFromServices(services...))
	case canvasruntime.WriteFacade:
		service := firstService(services...)
		if service == nil {
			toolErr = errors.New("canvas service unavailable")
		} else {
			result, canvasPlanState, toolErr = service.runCanvasCommandFacade(run, state, call, repo, policy)
		}
	default:
		return cloudAgentToolOutcome{}, false
	}
	return cloudAgentToolOutcome{result: result, toolErr: toolErr, canvasPlanState: canvasPlanState}, true
}
