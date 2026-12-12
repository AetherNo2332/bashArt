package runtime

// CallLimits is the frozen scalar policy; the host projects its configured policy.
type CallLimits struct {
	ToolCallsPerStep     int `json:"toolCallsPerStep"`
	ReadCallsPerRun      int `json:"readCallsPerRun"`
	StepsPerRun          int `json:"stepsPerRun"`
	MutationCallsPerStep int `json:"mutationCallsPerStep"`
}

type ReadBudget struct {
	ReadCallsUsed      int `json:"readCallsUsed"`
	ReadCallsLimit     int `json:"readCallsLimit"`
	ReadCallsRemaining int `json:"readCallsRemaining"`
}

func (limits CallLimits) WithDefaults() CallLimits {
	limits.MutationCallsPerStep = 1
	if limits.ToolCallsPerStep == 0 {
		limits.ToolCallsPerStep = DefaultRuntimeAgentToolCallsPerStep
	}
	if limits.ReadCallsPerRun == 0 {
		limits.ReadCallsPerRun = DefaultRuntimeAgentReadCallsPerRun
	}
	return limits
}

func (limits CallLimits) StepLimit(requested int) int {
	limit := AgentRequestedStepLimit(requested)
	if limits.StepsPerRun > 0 && (limit == 0 || limits.StepsPerRun < limit) {
		return limits.StepsPerRun
	}
	return limit
}

func (limits CallLimits) ReadBudget(used int) ReadBudget {
	limit := limits.WithDefaults().ReadCallsPerRun
	return ReadBudget{ReadCallsUsed: used, ReadCallsLimit: limit, ReadCallsRemaining: max(0, limit-used)}
}
