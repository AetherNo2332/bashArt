package runtime

import (
	"encoding/json"
	"errors"
)

const (
	RecoveryInvalidOutput      = "invalid_output"
	RecoveryTruncatedArguments = "truncated_tool_arguments"
	RecoveryEmptyOutput        = "empty_output"
	RecoveryEmptyEscalation    = "empty_output_escalated"
	RecoveryTruncatedStep      = "truncated_output_escalated"
)

var ErrRecoveryKind = errors.New("unsupported Agent output recovery")

// RecoveryState contains only recovery counters and switches. Calls and canonical
// messages remain owned by the checkpoint adapter, never by a second Run model.
type RecoveryState struct {
	Output RecoveryFacts
	Stop   StopRetryState
}

type RecoveryContext struct {
	Kind           string `json:"kind"`
	Detail         string `json:"detail,omitempty"`
	MaxToolCalls   int    `json:"maxToolCalls,omitempty"`
	MaxOutputBytes int    `json:"maxOutputBytes,omitempty"`
}

type RuntimeEvent struct {
	Kind    string
	Payload json.RawMessage
}

type RecoveryTransition struct {
	Next            RecoveryState
	ClearActiveTask bool
	ClearCalls      bool
	Context         *RecoveryContext
	Event           *RuntimeEvent
}

type RecoveryRequest struct {
	Kind           string
	Detail         string
	MaxOutputBytes int
	Limits         CallLimits
}

// PlanOutputRecovery does not advance Step or publish partial output. The host
// applies the returned cursor reset, context and event in its existing CAS write.
func PlanOutputRecovery(state RecoveryState, request RecoveryRequest) (RecoveryTransition, error) {
	transition := RecoveryTransition{Next: state, ClearActiveTask: true, ClearCalls: true}
	switch request.Kind {
	case RecoveryInvalidOutput:
		transition.Context = &RecoveryContext{Kind: request.Kind, Detail: request.Detail,
			MaxOutputBytes: request.MaxOutputBytes, MaxToolCalls: request.Limits.WithDefaults().ToolCallsPerStep}
	case RecoveryTruncatedArguments:
		transition.Context = &RecoveryContext{Kind: request.Kind}
	case RecoveryEmptyOutput, RecoveryEmptyEscalation:
		decision := RecoverOutput(state.Output, request.Kind)
		transition.Next.Output = RecoveryFacts{EmptyNudges: decision.EmptyNudges, EmptyEscalations: decision.EmptyEscalations,
			ForceThinkingOff: decision.ForceThinkingOff, BoostOutput: decision.BoostOutput}
		if decision.ContextKind != "" {
			transition.Context = &RecoveryContext{Kind: decision.ContextKind}
		}
		if decision.EventKind != "" {
			transition.Event = &RuntimeEvent{Kind: decision.EventKind, Payload: decision.EventPayload}
		}
	case RecoveryTruncatedStep:
		// Both legacy views describe the same switches. Output is authoritative
		// on entry; synchronize the stop view before saving restoration values.
		transition.Next.Stop.ForceThinkingOff = state.Output.ForceThinkingOff
		transition.Next.Stop.BoostStepOutputBudget = state.Output.BoostOutput
		CloudAgentEscalateTruncatedStep(&transition.Next.Stop)
		transition.Next.Output.ForceThinkingOff = transition.Next.Stop.ForceThinkingOff
		transition.Next.Output.BoostOutput = transition.Next.Stop.BoostStepOutputBudget
		transition.Event = &RuntimeEvent{Kind: "model_failure_recovered", Payload: json.RawMessage(`{"reason":"truncated_output_escalated","text":"上一步输出达到输出上限被截断；已关闭思考并放大输出预算重试同一步"}`)}
	default:
		return RecoveryTransition{}, ErrRecoveryKind
	}
	return transition, nil
}

// AcceptRecoveredStep restores only switches saved by truncated-output recovery,
// before another recovery ladder can change those switches again.
func AcceptRecoveredStep(state RecoveryState) RecoveryState {
	state.Stop.ForceThinkingOff = state.Output.ForceThinkingOff
	state.Stop.BoostStepOutputBudget = state.Output.BoostOutput
	CloudAgentRestoreEscalationSwitches(&state.Stop)
	state.Output.ForceThinkingOff = state.Stop.ForceThinkingOff
	state.Output.BoostOutput = state.Stop.BoostStepOutputBudget
	return state
}
