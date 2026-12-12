package runtime

import "testing"

// TestLogicalRouteIntersectionBudgetCrossedRouteStaysConsistent 保留原 bootstrap
// crossing-route 用例的自洽断言：窗口、输出预留与 overhead 必须来自同一条约束
// 路由，且三者与输入预算严格相等。
func TestLogicalRouteIntersectionBudgetCrossedRouteStaysConsistent(t *testing.T) {
	facts := []LogicalRouteFact{
		{Capability: "text", Index: 0},
		{Capability: "text", Index: 1},
	}
	smallWindow := RouteCapacity{ContextWindowTokens: 512_000, MaxOutputTokens: 64_000}
	largeWindow := RouteCapacity{ContextWindowTokens: 1_000_000, MaxOutputTokens: 16_000}
	resolve := func(fact LogicalRouteFact) (RouteCapacity, bool) {
		switch fact.Index {
		case 0:
			return smallWindow, true
		case 1:
			return largeWindow, true
		default:
			return RouteCapacity{}, false
		}
	}

	budget, ok := LogicalRouteIntersectionBudget(facts, resolve)
	if !ok {
		t.Fatal("two declared text routes must produce a budget")
	}
	if budget.ContextWindowTokens != 512_000 || budget.ReservedOutputTokens != 64_000 {
		t.Fatalf("constraining route = window:%d reserve:%d, want 512000/64000",
			budget.ContextWindowTokens, budget.ReservedOutputTokens)
	}
	if got := budget.ContextWindowTokens - budget.ReservedOutputTokens - budget.OverheadTokens; got != budget.InputBudgetTokens {
		t.Fatalf("crossed-route budget is inconsistent: %d-%d-%d = %d, want input budget %d",
			budget.ContextWindowTokens, budget.ReservedOutputTokens, budget.OverheadTokens, got, budget.InputBudgetTokens)
	}
}
