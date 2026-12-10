package runtime

import "yingce/backend/internal/agent/budget"

// Compatibility aliases retain the shared runtime API and exact type identity.
type ContextBudget = budget.ContextBudget
type RouteCapacity = budget.RouteCapacity

const (
	DefaultContextWindowTokens = budget.DefaultContextWindowTokens
	DefaultMaxOutputTokens     = budget.DefaultMaxOutputTokens
	MinContextWindowTokens     = budget.MinContextWindowTokens
	MaxContextWindowTokens     = budget.MaxContextWindowTokens
	MinOverheadTokens          = budget.MinOverheadTokens
	MaxOverheadTokens          = budget.MaxOverheadTokens
	MinInputTokens             = budget.MinInputTokens
	CompactionPercent          = budget.CompactionPercent
	BudgetVersion              = budget.BudgetVersion
)

var (
	DefaultBudget           = budget.DefaultBudget
	OverheadTokens          = budget.OverheadTokens
	EffectiveOutputReserve  = budget.EffectiveOutputReserve
	BudgetFor               = budget.BudgetFor
	RouteIntersectionBudget = budget.RouteIntersectionBudget
	EstimatedTokens         = budget.EstimatedTokens
	EstimatedRequestTokens  = budget.EstimatedRequestTokens
	BudgetMessage           = budget.BudgetMessage
	FormatTokenCount        = budget.FormatTokenCount
)
