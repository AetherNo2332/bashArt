package runtime

import "yingce/backend/internal/agent/limits"

const (
	MinRuntimeAgentStepOutputTokens     = limits.MinRuntimeAgentStepOutputTokens
	MaxRuntimeAgentStepOutputTokens     = limits.MaxRuntimeAgentStepOutputTokens
	DefaultRuntimeAgentStepOutputTokens = limits.DefaultRuntimeAgentStepOutputTokens
	MinRuntimeAgentStepTimeoutSeconds   = limits.MinRuntimeAgentStepTimeoutSeconds
	MaxRuntimeAgentStepTimeoutSeconds   = limits.MaxRuntimeAgentStepTimeoutSeconds
	DefaultRuntimeAgentStepTimeout      = limits.DefaultRuntimeAgentStepTimeout
	MinRuntimeAgentSessions             = limits.MinRuntimeAgentSessions
	MaxRuntimeAgentSessions             = limits.MaxRuntimeAgentSessions
	DefaultRuntimeAgentSessions         = limits.DefaultRuntimeAgentSessions
	DefaultRuntimeAgentToolCallsPerStep = limits.DefaultRuntimeAgentToolCallsPerStep
	MaxRuntimeAgentToolCallsPerStep     = limits.MaxRuntimeAgentToolCallsPerStep
	DefaultRuntimeAgentReadCallsPerRun  = limits.DefaultRuntimeAgentReadCallsPerRun
	MaxRuntimeAgentReadCallsPerRun      = limits.MaxRuntimeAgentReadCallsPerRun
	MaxRuntimeAgentStepsPerRun          = limits.MaxRuntimeAgentStepsPerRun
)

func AgentRequestedStepLimit(requested int) int { return limits.AgentRequestedStepLimit(requested) }
