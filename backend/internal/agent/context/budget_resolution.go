package context

import (
	"strings"
	agentbudget "yingce/backend/internal/agent/budget"
)

type BudgetSelection struct{ LogicalModelID, ChannelID, ChannelModelKey string }
type TextCapacity struct{ ContextWindowTokens, MaxOutputTokens, PromptMaxChars int }

// BudgetPort resolves facts; decisions about fallback, intersection and output
// reserve remain here. The host retains model/repository authority.
type BudgetPort interface {
	StepOutputLimit() (int, error)
	LogicalRouteCapacities(string) ([]agentbudget.RouteCapacity, error)
	ChannelCapacity(channelID, modelKey string) (TextCapacity, bool)
}

func ResolvedBudget(port BudgetPort, selection BudgetSelection) (agentbudget.ContextBudget, bool) {
	if missingContextPort(port) {
		return agentbudget.ContextBudget{}, false
	}
	output, err := port.StepOutputLimit()
	if err != nil {
		return agentbudget.ContextBudget{}, false
	}
	if id := strings.TrimSpace(selection.LogicalModelID); id != "" {
		routes, err := port.LogicalRouteCapacities(id)
		if err != nil {
			return agentbudget.ContextBudget{}, false
		}
		return agentbudget.RouteIntersectionBudget(routes, output)
	}
	text, ok := port.ChannelCapacity(selection.ChannelID, selection.ChannelModelKey)
	if !ok {
		return agentbudget.ContextBudget{}, false
	}
	reserve := agentbudget.EffectiveOutputReserve(text.ContextWindowTokens, text.MaxOutputTokens)
	if output > 0 {
		reserve = min(reserve, output)
	}
	budget := agentbudget.BudgetFor(text.ContextWindowTokens, reserve, "channel-model")
	return budget, budget.Configured
}
func RequestBudget(port BudgetPort, selection BudgetSelection) agentbudget.ContextBudget {
	if missingContextPort(port) {
		return agentbudget.DefaultBudget()
	}
	if budget, ok := ResolvedBudget(port, selection); ok {
		return budget
	}
	budget := agentbudget.DefaultBudget()
	if text, ok := port.ChannelCapacity(selection.ChannelID, selection.ChannelModelKey); ok && text.MaxOutputTokens > 0 {
		budget = agentbudget.BudgetFor(budget.ContextWindowTokens, min(budget.MaxOutputTokens, text.MaxOutputTokens), "default")
		budget.Configured = false
	}
	if output, err := port.StepOutputLimit(); err == nil && output > 0 {
		budget = agentbudget.BudgetFor(budget.ContextWindowTokens, min(budget.MaxOutputTokens, output), "default")
		budget.Configured = false
	}
	return budget.Seal()
}
