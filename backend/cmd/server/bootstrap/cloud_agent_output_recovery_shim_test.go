package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"

	agentcontext "yingce/backend/internal/agent/context"
	agentread "yingce/backend/internal/agent/read"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/readprojection"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Test-only compatibility layer for symbols that moved out of the deleted
// cloud_agent_output_recovery.go. Production code references the owner packages.

var isCloudAgentContinuationMessage = agentcontext.IsCloudAgentContinuationMessage
var isCloudAgentRuntimeFrame = agentcontext.IsCloudAgentRuntimeFrame
var cloudAgentHistoryUserInstructionCount = agentcontext.CloudAgentHistoryUserInstructionCount
var cloudAgentHistoryJSONSize = agentcontext.CloudAgentHistoryJSONSize
var trimCloudAgentTextHistory = agentcontext.TrimCloudAgentTextHistory

const cloudAgentHistoryKeepRounds = agentcontext.HistoryKeepRounds
const cloudAgentHistoryMaxBytes = agentcontext.HistoryMaxBytes

type cloudAgentRuntimeContext = canvasruntime.RuntimeContext
type cloudAgentRuntimeContextKind = canvasruntime.RuntimeContextKind

const (
	cloudAgentContextPlan               = canvasruntime.RuntimeContextPlan
	cloudAgentContextCompletionBlocked  = canvasruntime.RuntimeContextCompletionBlocked
	cloudAgentContextEmptyOutput        = canvasruntime.RuntimeContextEmptyOutput
	cloudAgentContextInvalidOutput      = canvasruntime.RuntimeContextInvalidOutput
	cloudAgentContextTruncatedArguments = canvasruntime.RuntimeContextTruncatedArguments
	cloudAgentContextStreamStalled      = canvasruntime.RuntimeContextStreamStalled
	cloudAgentRuntimeCallLimits         = canvasruntime.RuntimeContextCallLimits
	cloudAgentRuntimeCanvasReferences   = canvasruntime.RuntimeContextCanvasReferences
)

func cloudAgentRuntimeMessage(context cloudAgentRuntimeContext) map[string]any {
	return canvasruntime.RuntimeContextMessage(context)
}

func cloudAgentAppendReferenceContext(anchor cloudAgentCreativeAnchor, messages []map[string]any) []map[string]any {
	return canvasruntime.AppendReferenceContext(anchor, messages)
}

func cloudAgentLatestUserInstruction(messages []map[string]any) string {
	facts := make([]generation.TextMessage, len(messages))
	for i, m := range messages {
		facts[i] = generation.TextMessage{Role: stringField(m, "role"), Content: stringField(m, "content"), AgentContextSource: stringField(m, cloudAgentContextSourceKey)}
	}
	return agentcontext.LatestUserInstruction(facts)
}

func cloudAgentOutputViolation(text string, callCount int, limits cloudAgentCallLimits) string {
	return agentruntime.OutputViolation(text, callCount, cloudAgentMaxOutputBytes, agentruntime.CallLimits(limits))
}

func cloudAgentRecoveryState(state *cloudAgentRuntime) agentruntime.RecoveryState {
	return agentruntime.RecoveryState{
		Output: agentruntime.RecoveryFacts{EmptyNudges: state.EmptyOutputNudged, EmptyEscalations: state.EmptyOutputEscalated, ForceThinkingOff: state.ForceThinkingOff, BoostOutput: state.BoostStepOutputBudget},
		Stop:   *cloudAgentStopRetryView(state),
	}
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

type cloudAgentStepStopFacts = agentruntime.StepStopFacts

var normalizeCloudAgentStopReason = agentruntime.NormalizeCloudAgentStopReason
var cloudAgentStopReasonTruncated = agentruntime.CloudAgentStopReasonTruncated
var cloudAgentResponsesStatusFailed = agentruntime.CloudAgentResponsesStatusFailed
var cloudAgentStepStopFailureReason = agentruntime.CloudAgentStepStopFailureReason
var cloudAgentStepStopFailureMessage = agentruntime.CloudAgentStepStopFailureMessage
var cloudAgentStopReasonPartialAnswer = agentruntime.CloudAgentStopReasonPartialAnswer

func cloudAgentResponsesStopReason(status string, response map[string]interface{}) string {
	return runops.ResponsesStopReason(status, response)
}
func cloudAgentApplyStopReason(result map[string]interface{}, raw string) {
	runops.ApplyStopReason(result, raw)
}
func cloudAgentApplyStopFacts(result map[string]interface{}, terminalEventSeen, stopReasonPresent, streamDoneSeen bool) {
	runops.ApplyStopFacts(result, terminalEventSeen, stopReasonPresent, streamDoneSeen)
}
func cloudAgentStopReasonPayload(step int, taskID, raw, kind, disposition string, facts cloudAgentStepStopFacts, textBytes, reasoningBytes, toolCalls int) map[string]any {
	return runops.StopReasonEventPayload(step, taskID, raw, kind, disposition, facts, textBytes, reasoningBytes, toolCalls)
}

func cloudAgentDirectorPreviewPending(state *cloudAgentRuntime, call cloudAgentCall) bool {
	return state != nil && runops.DirectorPreviewPending(state.DirectorPreview, call)
}

func (s *Host) startCloudAgentDirectorPreview(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || state == nil {
		return runops.ErrUnavailable
	}
	directorRun, err := cloudAgentDirectorRun(run, state)
	if err != nil {
		return err
	}
	return runops.StartExecutionDirectorPreview(s.AgentCanvasDirector, directorRun, state.PiToolBatchTaskID, state.Step, call, canvasruntime.DirectorPreviewTimeout())
}

func (s *Host) advanceCloudAgentDirectorPreview(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || state == nil {
		return runops.ErrUnavailable
	}
	directorRun, err := cloudAgentDirectorRun(run, state)
	if err != nil {
		return err
	}
	return runops.AdvanceExecutionDirectorPreview(s.AgentCanvasDirector, directorRun, call)
}

func (s *Host) SubmitCloudAgentDirectorPreview(userID, runID, requestID, resourceID, message string) error {
	if s == nil {
		return runops.ErrUnavailable
	}
	return runops.SubmitDirectorOperation(s.AgentCanvasDirector, userID, runID, requestID, resourceID, message)
}

type cloudAgentDirectorPreview = canvasruntime.DirectorPreview
type cloudAgentDirectorPlan = canvasruntime.DirectorPlanSnapshot

const cloudAgentDirectorTool = canvasruntime.DirectorTool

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
	return snapshotDirectorExecution(row)
}

func (s *Host) ApplyAgentCanvasDirectorCommit(row *model.CloudAgentExecution, commit runops.DirectorCommit) error {
	if s == nil || row == nil {
		return runops.ErrUnavailable
	}
	return applyDirectorCommit(row, commit)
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

func canvasReadAdapter() canvasruntime.ReadAdapter {
	return readprojection.Adapter()
}
func canvasReadProjection() canvasruntime.ReadProjection {
	return readprojection.Default()
}
