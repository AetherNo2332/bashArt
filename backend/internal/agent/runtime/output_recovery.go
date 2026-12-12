package runtime

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const StepTimeoutMessage = "画布 Agent 单步模型调用超时"
const StepOperation = "cloud_agent_step"
const StepBoostFallbackOutputTokens = 32_768
const MaxEmptyOutputNudges = 2
const MaxEmptyOutputEscalations = 1
const MaxStreamStallRetries = 1

type TaskFailure struct{ ID, Operation, Status, Error string }

func ModelOperation(operation string) bool {
	return operation == "cloud_agent" || operation == StepOperation || operation == "cloud_agent_context_compaction"
}
func StepTimedOut(task TaskFailure) bool {
	return task.Status != "succeeded" && strings.Contains(task.Error, StepTimeoutMessage)
}
func EmptyModelOutput(task TaskFailure) bool {
	return task.Status != "succeeded" && strings.Contains(task.Error, "没有返回内容")
}
func StreamStalled(task TaskFailure) bool {
	raw := strings.ToLower(task.Error)
	return task.Status != "succeeded" && (strings.Contains(raw, "upstream stalled") || strings.Contains(raw, "no response data within"))
}
func TruncatedToolArguments(task TaskFailure) bool {
	return strings.Contains(task.Error, "工具参数不是完整 JSON")
}
func OutputViolation(text string, calls, maxBytes int, limits CallLimits) string {
	if len(text) > maxBytes {
		return fmt.Sprintf("正文 %d 字节，超过单步 %d 字节上限", len(text), maxBytes)
	}
	if calls > limits.WithDefaults().ToolCallsPerStep {
		return fmt.Sprintf("一次发起了 %d 个工具调用，超过单步 %d 个上限", calls, limits.WithDefaults().ToolCallsPerStep)
	}
	return ""
}

type RecoveryFacts struct {
	EmptyNudges, EmptyEscalations int
	ForceThinkingOff, BoostOutput bool
}
type RecoveryDecision struct {
	EmptyNudges, EmptyEscalations int
	ForceThinkingOff, BoostOutput bool
	ClearActiveTask, ClearCalls   bool
	ContextKind                   string
	EventKind                     string
	EventPayload                  json.RawMessage
}

func RecoverOutput(facts RecoveryFacts, kind string) RecoveryDecision {
	decision := RecoveryDecision{EmptyNudges: facts.EmptyNudges, EmptyEscalations: facts.EmptyEscalations, ForceThinkingOff: facts.ForceThinkingOff, BoostOutput: facts.BoostOutput, ClearActiveTask: true, ClearCalls: true, ContextKind: kind}
	switch kind {
	case "empty_output":
		decision.EmptyNudges++
	case "empty_output_escalated":
		decision.EmptyEscalations++
		decision.ForceThinkingOff, decision.BoostOutput = true, true
		decision.ContextKind = ""
		decision.EventKind = "model_failure_recovered"
		decision.EventPayload = json.RawMessage(`{"reason":"empty_output_escalated","text":"上游连续返回空内容；已关闭思考并放大输出预算重试同一步"}`)
	}
	return decision
}

type StepPolicy struct {
	OutputTokens, TimeoutSeconds, TextTimeoutMinutes int
	Calls                                            CallLimits
}
type StepLimits struct {
	CallLimits   CallLimits
	OutputTokens int
	Timeout      time.Duration
}

func ResolveStepLimits(policy StepPolicy) StepLimits {
	duration := time.Duration(policy.TextTimeoutMinutes) * time.Minute
	if policy.TimeoutSeconds > 0 {
		duration = time.Duration(policy.TimeoutSeconds) * time.Second
	}
	return StepLimits{CallLimits: policy.Calls, OutputTokens: policy.OutputTokens, Timeout: duration}
}
func StepOutputBudget(tokens int, boosted bool) int {
	if !boosted {
		return tokens
	}
	if tokens <= 0 {
		return StepBoostFallbackOutputTokens
	}
	return min(tokens, MaxRuntimeAgentStepOutputTokens)
}
