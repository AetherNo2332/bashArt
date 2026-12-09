package app

import (
	"encoding/json"
	"fmt"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/generation"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func cloudAgentOutputViolation(text string, callCount int, limits cloudAgentCallLimits) string {
	if len(text) > cloudAgentMaxOutputBytes {
		return fmt.Sprintf("正文 %d 字节，超过单步 %d 字节上限", len(text), cloudAgentMaxOutputBytes)
	}
	if callCount > limits.withDefaults().ToolCallsPerStep {
		return fmt.Sprintf("一次发起了 %d 个工具调用，超过单步 %d 个上限", callCount, limits.withDefaults().ToolCallsPerStep)
	}
	return ""
}

func (s *Service) correctCloudAgentOutput(run *model.CloudAgentExecution, state *cloudAgentRuntime, violation string) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state.Canonical.Messages = append(state.Canonical.Messages, cloudAgentRuntimeMessage(cloudAgentRuntimeContext{
			Kind: cloudAgentContextInvalidOutput, Detail: violation,
			MaxOutputBytes: cloudAgentMaxOutputBytes, MaxToolCalls: state.callLimits().ToolCallsPerStep,
		}))
		state.ActiveTaskID = ""
		state.Calls = nil
		state.CallIndex = 0
		return cloudAgentSave(current, state)
	})
}

func cloudAgentTruncatedToolArguments(task *model.Task) bool {
	if task == nil {
		return false
	}
	return strings.Contains(task.Error, "工具参数不是完整 JSON")
}

func (s *Service) correctCloudAgentTruncatedCalls(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state.Canonical.Messages = append(state.Canonical.Messages, cloudAgentRuntimeMessage(cloudAgentRuntimeContext{Kind: cloudAgentContextTruncatedArguments}))
		state.ActiveTaskID = ""
		state.Calls = nil
		state.CallIndex = 0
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
	view := cloudAgentStopRetryView(state)
	agentruntime.CloudAgentRestoreEscalationSwitches(view)
	cloudAgentStopRetryWriteback(state, view)
}

func cloudAgentEscalateTruncatedStep(runID string, state *cloudAgentRuntime) {
	if state == nil {
		return
	}
	view := cloudAgentStopRetryView(state)
	agentruntime.CloudAgentEscalateTruncatedStep(view)
	cloudAgentStopRetryWriteback(state, view)
	state.ActiveTaskID = ""
	state.Calls = nil
	state.CallIndex = 0
	if runID != "" {
		state.event(runID, "model_failure_recovered", map[string]any{"reason": "truncated_output_escalated", "text": "上一步输出达到输出上限被截断；已关闭思考并放大输出预算重试同一步"})
	}
}
