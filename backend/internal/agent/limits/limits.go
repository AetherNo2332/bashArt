package limits

// Agent execution limits are shared by admission, checkpoint validation and
// administrator policy. Business policy selects values within these bounds.
const (
	MinRuntimeAgentStepOutputTokens     = 256
	MaxRuntimeAgentStepOutputTokens     = 131_072
	DefaultRuntimeAgentStepOutputTokens = 16_384
	MinRuntimeAgentStepTimeoutSeconds   = 30
	MaxRuntimeAgentStepTimeoutSeconds   = 3_600
	DefaultRuntimeAgentStepTimeout      = 0
	MinRuntimeAgentSessions             = 1
	MaxRuntimeAgentSessions             = 64
	DefaultRuntimeAgentSessions         = 30
	DefaultRuntimeAgentToolCallsPerStep = 8
	MaxRuntimeAgentToolCallsPerStep     = 64
	DefaultRuntimeAgentReadCallsPerRun  = 32
	MaxRuntimeAgentReadCallsPerRun      = 9_999
	MaxRuntimeAgentStepsPerRun          = 9_999
)

// AgentRequestedStepLimit keeps zero as the absence of a request-specific cap.
func AgentRequestedStepLimit(requested int) int {
	if requested <= 0 {
		return 0
	}
	return min(requested, MaxRuntimeAgentStepsPerRun)
}
