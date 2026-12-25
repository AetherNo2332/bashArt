// axis: agentgateway.api.policy | root: AgentPolicy

package api

// KeyAgentPolicy is the agentgateway-owned policy document key migrated from
// the retired runtime_policy.task.agent_* leaves (OD-2026-12-23-13).
const KeyAgentPolicy = "agent.policy"

// Bounds and built-in defaults for AgentPolicy. They match the retired
// runtime_policy agent limits so an unpinned deployment keeps the same bounds.
const (
	DefaultMaxStepsPerTurn = 12
	MinMaxStepsPerTurn     = 1
	MaxMaxStepsPerTurn     = 100

	DefaultMaxToolCallsPerStep = 8
	MinMaxToolCallsPerStep     = 1
	MaxMaxToolCallsPerStep     = 64

	DefaultMaxQueuePerSession = 10
	MinMaxQueuePerSession     = 1
	MaxMaxQueuePerSession     = 100

	DefaultMaxQueuePerUser = 20
	MinMaxQueuePerUser     = 1
	MaxMaxQueuePerUser     = 200
)

// AgentPolicy is the agent runtime budget document stored under KeyAgentPolicy.
// Zero means "absent" and is filled from the built-in default on read/save;
// negative, below-floor or over-ceiling values are rejected on save.
type AgentPolicy struct {
	MaxStepsPerTurn     int `json:"max_steps_per_turn"`
	MaxToolCallsPerStep int `json:"max_tool_calls_per_step"`
	MaxQueuePerSession  int `json:"max_queue_per_session"`
	MaxQueuePerUser     int `json:"max_queue_per_user"`
}
