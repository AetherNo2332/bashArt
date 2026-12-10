package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"yingce/backend/internal/agent/checkpointpatch"
	agentcontext "yingce/backend/internal/agent/context"
	agentread "yingce/backend/internal/agent/read"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/generation"
	projectagent "yingce/backend/internal/project/agentadapter"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func cloudAgentOutputViolation(text string, callCount int, limits cloudAgentCallLimits) string {
	return agentruntime.OutputViolation(text, callCount, cloudAgentMaxOutputBytes, agentruntime.CallLimits(limits))
}
func cloudAgentRecoveryState(state *cloudAgentRuntime) agentruntime.RecoveryState {
	return agentruntime.RecoveryState{
		Output: agentruntime.RecoveryFacts{EmptyNudges: state.EmptyOutputNudged, EmptyEscalations: state.EmptyOutputEscalated, ForceThinkingOff: state.ForceThinkingOff, BoostOutput: state.BoostStepOutputBudget},
		Stop:   *cloudAgentStopRetryView(state),
	}
}
func cloudAgentAdoptRecovery(state *cloudAgentRuntime, next agentruntime.RecoveryState) {
	cloudAgentStopRetryWriteback(state, &next.Stop)
	state.EmptyOutputNudged, state.EmptyOutputEscalated = next.Output.EmptyNudges, next.Output.EmptyEscalations
	state.ForceThinkingOff, state.BoostStepOutputBudget = next.Output.ForceThinkingOff, next.Output.BoostOutput
}
func cloudAgentApplyRecovery(runID string, state *cloudAgentRuntime, request agentruntime.RecoveryRequest) error {
	transition, err := agentruntime.PlanOutputRecovery(cloudAgentRecoveryState(state), request)
	if err != nil {
		return err
	}
	cloudAgentAdoptRecovery(state, transition.Next)
	if transition.ClearActiveTask {
		state.ActiveTaskID = ""
	}
	if transition.ClearCalls {
		state.Calls = nil
		state.CallIndex = 0
	}
	if context := transition.Context; context != nil {
		state.Canonical.Messages = append(state.Canonical.Messages, cloudAgentRuntimeMessage(cloudAgentRuntimeContext{Kind: cloudAgentRuntimeContextKind(context.Kind), Detail: context.Detail, MaxOutputBytes: context.MaxOutputBytes, MaxToolCalls: context.MaxToolCalls}))
	}
	if transition.Event != nil && runID != "" {
		state.event(runID, transition.Event.Kind, contextMetricResult(transition.Event.Payload, nil))
	}
	return nil
}
func (s *Host) correctCloudAgentOutput(run *model.CloudAgentExecution, state *cloudAgentRuntime, violation string) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		if err := cloudAgentApplyRecovery(run.ID, state, agentruntime.RecoveryRequest{Kind: agentruntime.RecoveryInvalidOutput, Detail: violation, MaxOutputBytes: cloudAgentMaxOutputBytes, Limits: agentruntime.CallLimits(state.callLimits())}); err != nil {
			return err
		}
		return cloudAgentSave(current, state)
	})
}

func cloudAgentTruncatedToolArguments(task *model.Task) bool {
	return task != nil && agentruntime.TruncatedToolArguments(cloudAgentFailureFacts(task))
}
func (s *Host) correctCloudAgentTruncatedCalls(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		if err := cloudAgentApplyRecovery(run.ID, state, agentruntime.RecoveryRequest{Kind: agentruntime.RecoveryTruncatedArguments}); err != nil {
			return err
		}
		return cloudAgentSave(current, state)
	})
}

var isCloudAgentContinuationMessage = agentcontext.IsCloudAgentContinuationMessage

var isCloudAgentLegacyRuntimeFrame = agentcontext.IsCloudAgentLegacyRuntimeFrame

var isCloudAgentRuntimeFrame = agentcontext.IsCloudAgentRuntimeFrame

var cloudAgentHistoryUserInstructionCount = agentcontext.CloudAgentHistoryUserInstructionCount

var cloudAgentHistoryJSONSize = agentcontext.CloudAgentHistoryJSONSize

var dropOldestCloudAgentHistoryRound = agentcontext.DropOldestCloudAgentHistoryRound

var trimCloudAgentTextHistory = agentcontext.TrimCloudAgentTextHistory

const cloudAgentHistoryKeepRounds = agentcontext.HistoryKeepRounds

const cloudAgentHistoryMaxBytes = agentcontext.HistoryMaxBytes

const (
	cloudAgentMaxOutputBytes       = agentcontext.MaxOutputBytes
	cloudAgentRuntimeContextMarker = agentcontext.RuntimeContextMarker
	cloudAgentContextSourceKey     = agentcontext.ContextSourceKey
)

type cloudAgentRuntimeContextKind string

const (
	cloudAgentContextPlan               cloudAgentRuntimeContextKind = "plan_state"
	cloudAgentContextCompletionBlocked  cloudAgentRuntimeContextKind = "completion_blocked"
	cloudAgentContextEmptyOutput        cloudAgentRuntimeContextKind = "empty_output"
	cloudAgentContextInvalidOutput      cloudAgentRuntimeContextKind = "invalid_output"
	cloudAgentContextTruncatedArguments cloudAgentRuntimeContextKind = "truncated_tool_arguments"
	cloudAgentContextStreamStalled      cloudAgentRuntimeContextKind = "stream_stalled"
	cloudAgentRuntimeCallLimits         cloudAgentRuntimeContextKind = "call_limits"
	cloudAgentRuntimeCanvasReferences   cloudAgentRuntimeContextKind = "canvas_references"
)

type cloudAgentRuntimeContext struct {
	Source              string                       `json:"source"`
	Kind                cloudAgentRuntimeContextKind `json:"kind"`
	Items               []cloudAgentPlanItem         `json:"items,omitempty"`
	Detail              string                       `json:"detail,omitempty"`
	MaxToolCalls        int                          `json:"maxToolCalls,omitempty"`
	MaxOutputBytes      int                          `json:"maxOutputBytes,omitempty"`
	CallLimits          *cloudAgentCallLimits        `json:"callLimits,omitempty"`
	ReadToolCalls       int                          `json:"readToolCalls,omitempty"`
	ReferenceCandidates []cloudAgentReferenceAnchor  `json:"referenceCandidates,omitempty"`
}

func cloudAgentRuntimeMessage(context cloudAgentRuntimeContext) map[string]any {
	context.Source = "runtime"
	encoded, _ := json.Marshal(context)
	message := agentcontext.RuntimeMessage(encoded)
	return map[string]any{"role": message.Role, "content": message.Content, cloudAgentContextSourceKey: message.AgentContextSource}
}

func cloudAgentAppendReferenceContext(anchor cloudAgentCreativeAnchor, messages []map[string]any) []map[string]any {
	if anchor.Version < cloudAgentRuntimeReferenceAnchorVersion || len(anchor.ReferenceAssets) == 0 {
		return messages
	}
	return append(messages[:len(messages):len(messages)], cloudAgentRuntimeMessage(cloudAgentRuntimeContext{
		Kind: cloudAgentRuntimeCanvasReferences, ReferenceCandidates: anchor.ReferenceAssets,
	}))
}

func cloudAgentLatestUserInstruction(messages []map[string]any) string {
	facts := make([]generation.TextMessage, len(messages))
	for i, m := range messages {
		facts[i] = generation.TextMessage{Role: stringField(m, "role"), Content: stringField(m, "content"), AgentContextSource: stringField(m, cloudAgentContextSourceKey)}
	}
	return agentcontext.LatestUserInstruction(facts)
}

const cloudAgentStopKindStop = agentruntime.CloudAgentStopKindStop

const cloudAgentStopKindToolCalls = agentruntime.CloudAgentStopKindToolCalls

const cloudAgentStopKindLength = agentruntime.CloudAgentStopKindLength

const cloudAgentStopKindContextLimit = agentruntime.CloudAgentStopKindContextLimit

const cloudAgentStopKindPause = agentruntime.CloudAgentStopKindPause

const cloudAgentStopKindRefusal = agentruntime.CloudAgentStopKindRefusal

const cloudAgentStopKindContentFilter = agentruntime.CloudAgentStopKindContentFilter

const cloudAgentStopKindIncompleteUnknown = agentruntime.CloudAgentStopKindIncompleteUnknown

const cloudAgentStopKindUnknown = agentruntime.CloudAgentStopKindUnknown

const cloudAgentMaxTruncatedStepEscalations = agentruntime.CloudAgentMaxTruncatedStepEscalations

const cloudAgentStepDispositionAccept = agentruntime.CloudAgentStepDispositionAccept

const cloudAgentStepDispositionRetry = agentruntime.CloudAgentStepDispositionRetry

const cloudAgentStepDispositionFail = agentruntime.CloudAgentStepDispositionFail

const cloudAgentTruncatedStepReason = agentruntime.CloudAgentTruncatedStepReason

type cloudAgentStepStopFacts = agentruntime.StepStopFacts

type cloudAgentEscalationRestore = agentruntime.EscalationRestore

var normalizeCloudAgentStopReason = agentruntime.NormalizeCloudAgentStopReason

func cloudAgentResponsesStopReason(status string, response map[string]interface{}) string {
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "" {
		status = strings.ToLower(strings.TrimSpace(stringField(response, "status")))
	}
	switch status {
	case "incomplete":
		// `incomplete_details.reason` 才是截断与内容过滤的区分点（如 max_output_tokens / content_filter）。
		if details, ok := response["incomplete_details"].(map[string]interface{}); ok {
			if reason := strings.TrimSpace(stringField(details, "reason")); reason != "" {
				return reason
			}
		}
		return "incomplete"
	case "completed":
		return "completed"
	case "failed", "cancelled", "canceled", "queued", "in_progress":
		// 这些不是"说完了"：返回值刻意不等于 completed，交给归一化落到 unknown。
		return status
	default:
		return status
	}
}

var cloudAgentStopReasonTruncated = agentruntime.CloudAgentStopReasonTruncated

var cloudAgentStopReasonLabel = agentruntime.CloudAgentStopReasonLabel

func cloudAgentApplyStopReason(result map[string]interface{}, raw string) {
	if result == nil {
		return
	}
	raw = strings.TrimSpace(raw)
	result["stopReason"] = raw
	result["stopReasonKind"] = normalizeCloudAgentStopReason(raw)
}

func cloudAgentApplyStopFacts(result map[string]interface{}, terminalEventSeen, stopReasonPresent, streamDoneSeen bool) {
	if result == nil {
		return
	}
	result["terminalEventSeen"] = terminalEventSeen
	result["stopReasonPresent"] = stopReasonPresent
	result["streamDoneSeen"] = streamDoneSeen
}

var cloudAgentResponsesStatusFailed = agentruntime.CloudAgentResponsesStatusFailed

var cloudAgentStepStopFailureReason = agentruntime.CloudAgentStepStopFailureReason

var cloudAgentStepStopFailureMessage = agentruntime.CloudAgentStepStopFailureMessage

func cloudAgentStopReasonPayload(step int, taskID, raw, kind, disposition string, facts cloudAgentStepStopFacts, textBytes, reasoningBytes, toolCalls int) map[string]any {
	return map[string]any{
		"step":              step,
		"taskId":            taskID,
		"stopReason":        raw,
		"stopReasonKind":    kind,
		"terminalEventSeen": facts.TerminalEventSeen,
		"stopReasonPresent": facts.StopReasonPresent,
		"streamDoneSeen":    facts.StreamDoneSeen,
		"truncated":         cloudAgentStopReasonTruncated(kind),
		"partialAnswer":     cloudAgentStopReasonPartialAnswer(kind),
		"disposition":       disposition,
		"textBytes":         textBytes,
		"reasoningBytes":    reasoningBytes,
		"toolCalls":         toolCalls,
	}
}

var cloudAgentStopReasonPartialAnswer = agentruntime.CloudAgentStopReasonPartialAnswer

func cloudAgentStopRetryView(state *cloudAgentRuntime) *agentruntime.StopRetryState {
	if state == nil {
		return nil
	}
	return &agentruntime.StopRetryState{TruncatedStepEscalated: state.TruncatedStepEscalated, ForceThinkingOff: state.ForceThinkingOff, BoostStepOutputBudget: state.BoostStepOutputBudget, EscalationRestore: state.EscalationRestore}
}

func cloudAgentStopRetryWriteback(state *cloudAgentRuntime, view *agentruntime.StopRetryState) {
	if state == nil || view == nil {
		return
	}
	state.TruncatedStepEscalated = view.TruncatedStepEscalated
	state.ForceThinkingOff = view.ForceThinkingOff
	state.BoostStepOutputBudget = view.BoostStepOutputBudget
	state.EscalationRestore = view.EscalationRestore
}

func cloudAgentStepStopDisposition(state *cloudAgentRuntime, kind string) string {
	return agentruntime.CloudAgentStepStopDisposition(cloudAgentStopRetryView(state), kind)
}

func cloudAgentRestoreEscalationSwitches(state *cloudAgentRuntime) {
	if state != nil {
		cloudAgentAdoptRecovery(state, agentruntime.AcceptRecoveredStep(cloudAgentRecoveryState(state)))
	}
}

func cloudAgentEscalateTruncatedStep(runID string, state *cloudAgentRuntime) {
	if state != nil {
		_ = cloudAgentApplyRecovery(runID, state, agentruntime.RecoveryRequest{Kind: agentruntime.RecoveryTruncatedStep})
	}
}

func cloudAgentDirectorPreviewPending(state *cloudAgentRuntime, call cloudAgentCall) bool {
	return state != nil && state.DirectorPreview != nil && state.DirectorPreview.CallID == call.ID && call.Function.Name == cloudAgentDirectorTool
}

// startCloudAgentDirectorPreview 发出 director_open 并把调用挂起为 awaiting_viewport。
// 等待只在检查点里：浏览器回传或超时都由下一次推进处理。

func (s *Host) startCloudAgentDirectorPreview(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || state == nil {
		return runops.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	requestID := runops.DirectorRequestID(run.UserID, run.ID, state.PiToolBatchTaskID, state.Step, call.ID)
	return runops.StartDirectorOperation(s.AgentCanvasDirector, runops.DirectorRun{UserID: run.UserID, RunID: run.ID, CanvasID: run.CanvasID, Status: run.Status, Revision: run.Revision, Checkpoint: raw}, call, requestID, canvasruntime.DirectorPreviewTimeout())
}

// advanceCloudAgentDirectorPreview 只处理超时：未到期时什么都不写，保持挂起。

func (s *Host) advanceCloudAgentDirectorPreview(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || state == nil {
		return runops.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return runops.AdvanceDirectorOperation(s.AgentCanvasDirector, runops.DirectorRun{UserID: run.UserID, RunID: run.ID, CanvasID: run.CanvasID, Status: run.Status, Revision: run.Revision, Checkpoint: raw}, call)
}

// SubmitCloudAgentDirectorPreview 接收浏览器导演台的录制结果并恢复挂起的 director 调用。
// 运行归属、requestId 与资源归属都在这里校验；videoResourceId 与 errorMessage 必须二选一。

func (s *Host) SubmitCloudAgentDirectorPreview(userID, runID, requestID, resourceID, message string) error {
	if s == nil {
		return runops.ErrUnavailable
	}
	return runops.SubmitDirectorOperation(s.AgentCanvasDirector, userID, runID, requestID, resourceID, message)
}

var cloudAgentDirectorPreviewAction = runops.DirectorPreviewAction

type cloudAgentDirectorPreview = canvasruntime.DirectorPreview

type cloudAgentDirectorPlan = canvasruntime.DirectorPlanSnapshot

func cloudAgentDirectorToolSchema(readOnly bool) map[string]any {
	return canvasReadPortObject(canvasruntime.DirectorToolSchema(readOnly))
}

func cloudAgentDirectorContracts(schema map[string]any) {
	updated := canvasRuleMust[map[string]any](canvasruntime.DirectorContracts(canvasReadPortJSON(schema)))
	clear(schema)
	for key, value := range updated {
		schema[key] = value
	}
}

func cloudAgentDirectorOpenPayload(canvasID, nodeID, sceneID, shotID, action, requestID string) map[string]any {
	return canvasReadPortObject(canvasruntime.DirectorOpenPayload(canvasID, nodeID, sceneID, shotID, action, requestID))
}

func cloudAgentRecordDirectorRead(state *cloudAgentRuntime, fields map[string]any) {
	if state == nil {
		return
	}
	state.ServerSnapshotHashes = agentread.RecordDirectorRead(state.ServerSnapshotHashes, fields)
}

func cloudAgentDirectorCallWithRead(state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentCall, error) {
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

func (s *Host) AgentCanvasDirectorSnapshot(row *model.CloudAgentExecution) (json.RawMessage, error) {
	if s == nil {
		return nil, runops.ErrUnavailable
	}
	state, err := cloudAgentDecode(row)
	if err != nil {
		return nil, err
	}
	return json.Marshal(state)
}

func (s *Host) ApplyAgentCanvasDirectorCommit(row *model.CloudAgentExecution, commit runops.DirectorCommit) error {
	if s == nil || row == nil {
		return runops.ErrUnavailable
	}
	state, err := cloudAgentDecode(row)
	if err != nil {
		return err
	}
	return runops.ApplyDirectorCommit(cloudAgentDirectorCommitCodec{row: row, state: &state}, commit)
}

type cloudAgentDirectorCommitCodec struct {
	row   *model.CloudAgentExecution
	state *cloudAgentRuntime
}

func (c cloudAgentDirectorCommitCodec) ApplyDirectorChanges(changes []checkpointpatch.Change) error {
	return cloudAgentApplyCheckpointChanges(c.state, changes)
}
func (c cloudAgentDirectorCommitCodec) SetDirectorWait(phase, kind, id, reason string) {
	c.row.RuntimePhase, c.row.WaitKind, c.row.WaitID, c.row.WaitReason = phase, kind, id, reason
}
func (c cloudAgentDirectorCommitCodec) DirectorEvent(event runops.DirectorEvent) error {
	var payload map[string]any
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}
	c.state.event(c.row.ID, event.Kind, payload)
	return nil
}
func (c cloudAgentDirectorCommitCodec) DirectorToolResult(call canvasruntime.Call, raw json.RawMessage, toolErr error) error {
	var result any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &result); err != nil {
			return err
		}
	}
	cloudAgentRecordToolResult(c.row, c.state, call, result, toolErr)
	return nil
}
func (c cloudAgentDirectorCommitCodec) SaveDirector() error {
	return cloudAgentSave(c.row, c.state)
}

func (s *Host) PrepareAgentCanvasDirectorPreview(tx *repository.Repository, userID, canvasID string, call canvasruntime.Call) (*canvasruntime.DirectorPreview, error) {
	owner, err := agentDirectorCanvas(s, tx)
	if err != nil {
		return nil, err
	}
	return owner.Preview(userID, canvasID, call)
}

func (s *Host) AgentCanvasDirectorBusinessError(err error) bool {
	return cloudAgentToolErrorIsBusiness(err)
}

func (s *Host) WakeAgentCanvasDirector() {
	if s != nil {
		s.AgentOperationsRuntime.Wake()
	}
}

func agentDirectorCanvas(s *Host, tx *repository.Repository) (runops.DirectorCanvas, error) {
	if s == nil {
		return nil, fmt.Errorf("director host unavailable: %w", runops.ErrUnavailable)
	}
	if tx == nil {
		return nil, fmt.Errorf("director transaction unavailable: %w", runops.ErrUnavailable)
	}
	if s.AgentCanvasDirectorForStore == nil {
		return nil, fmt.Errorf("director store binding unavailable: %w", runops.ErrUnavailable)
	}
	owner, err := s.AgentCanvasDirectorForStore(tx)
	if err != nil {
		return nil, err
	}
	if owner == nil {
		return nil, fmt.Errorf("director canvas unavailable: %w", runops.ErrUnavailable)
	}
	return owner, nil
}

const cloudAgentDirectorTool = canvasruntime.DirectorTool

// The complete rollback/CAS state machine is runops.ExecuteWithEditLease. This
// adapter alone restores process-only runtime fields with the shared codec.
type cloudAgentLeaseAttempt struct {
	service *Host
	run     *model.CloudAgentExecution
	state   *cloudAgentRuntime
}

func (h cloudAgentLeaseAttempt) Presence() {
	if h.run != nil && h.state != nil && h.state.CallIndex >= 0 && h.state.CallIndex < len(h.state.Calls) && (h.run.Status == "running" || h.run.Status == "queued") {
		h.service.publishCloudAgentToolPresence(h.run, h.state, h.state.Calls[h.state.CallIndex])
	}
}
func (h cloudAgentLeaseAttempt) GuardedWrite() bool {
	return h.run != nil && h.state != nil && h.state.CallIndex >= 0 && h.state.CallIndex < len(h.state.Calls) && cloudAgentWriteCall(h.state.Calls[h.state.CallIndex])
}
func (h cloudAgentLeaseAttempt) Attempt() error {
	return h.service.executeCloudAgentToolCallAttempt(h.run, h.state)
}
func (h cloudAgentLeaseAttempt) EditLease(err error) bool {
	var lease *repository.CanvasEditLeaseError
	return errors.As(err, &lease)
}
func (h cloudAgentLeaseAttempt) Snapshot() (func(error) error, error) {
	baseline := *h.state
	encoded, err := json.Marshal(h.state)
	if err != nil {
		return nil, err
	}
	call := h.state.Calls[h.state.CallIndex]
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
		err := h.service.persistCloudAgentLeaseRejection(h.run, &restored, call, lease)
		if err == nil {
			*h.state = restored
		}
		return err
	}, nil
}
func (s *Host) executeCloudAgentToolCall(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	return runops.ExecuteWithEditLease(cloudAgentLeaseAttempt{s, run, state})
}
func (s *Host) persistCloudAgentLeaseRejection(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, lease *repository.CanvasEditLeaseError) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		cloudAgentRecordToolResult(current, state, call, nil, lease)
		return cloudAgentSave(current, state)
	})
}

func cloudAgentMediaApprovalPreview(plan *cloudAgentMediaPlan, modelName string) cloudAgentApprovalPreview {
	a := plan.Args
	return canvasruntime.MediaApprovalPreview(canvasruntime.MediaApprovalInput{Mode: a.Mode, Title: a.Title, NodeID: a.NodeID, Intent: a.Intent, ReferenceNodeIDs: a.ReferenceNodeIDs, Duration: a.Duration, Size: a.Size, Quality: a.Quality, VideoGenerateAudio: a.VideoGenerateAudio, CurrentTitle: plan.CurrentTitle, CurrentVersion: plan.CurrentVersion, Consumers: plan.Consumers}, modelName)
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.

func canvasReadAdapter() canvasruntime.ReadAdapter {
	return canvasruntime.ReadAdapter{Host: canvasReadProjection()}
}
func canvasReadProjection() canvasruntime.ReadProjection {
	return canvasruntime.ReadProjection{Characters: projectagent.CharacterReadHost{}, Observed: func(raw json.RawMessage) bool {
		cache, ok := mediaflow.DecodeVisionCache(raw)
		var v struct {
			Stale bool `json:"stale"`
		}
		return ok && json.Unmarshal(cache, &v) == nil && !v.Stale
	}}
}

func firstService(services ...*Host) *Host {
	if len(services) > 0 {
		return services[0]
	}
	return nil
}
func nilReadPort(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}
