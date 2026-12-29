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

	DefaultMaxTokensPerStep = 16_384
	MinMaxTokensPerStep     = 1
	MaxMaxTokensPerStep     = 131_072

	DefaultMaxCostMicrocredits int64 = 50_000
	MinMaxCostMicrocredits     int64 = 1
	MaxMaxCostMicrocredits     int64 = 1_000_000_000

	DefaultContextWindow = 131_072
	MinContextWindow     = 1
	MaxContextWindow     = 4_194_304

	DefaultMaxReadCallsPerRun = 20
	MinMaxReadCallsPerRun     = 1
	MaxMaxReadCallsPerRun     = 200
)

// AgentPolicy is the agent runtime budget document stored under KeyAgentPolicy.
// Zero means "absent" and is filled from the built-in default on read/save;
// negative, below-floor or over-ceiling values are rejected on save.
type AgentPolicy struct {
	MaxStepsPerTurn     int   `json:"max_steps_per_turn"`
	MaxToolCallsPerStep int   `json:"max_tool_calls_per_step"`
	MaxQueuePerSession  int   `json:"max_queue_per_session"`
	MaxQueuePerUser     int   `json:"max_queue_per_user"`
	MaxTokensPerStep    int   `json:"max_tokens_per_step"`
	MaxCostMicrocredits int64 `json:"max_cost_microcredits"`
	ContextWindow       int   `json:"context_window"`
	MaxReadCallsPerRun  int   `json:"max_read_calls_per_run"`
}
