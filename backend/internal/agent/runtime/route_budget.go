package runtime

import "yingce/backend/internal/analytics"

// LogicalRouteFact 是一条缓存逻辑路由的中立事实：运行时规则只关心能力声明，
// 并通过 Index 把容量解析交还调用方。渠道模型（含未类型化能力配置）留在组合根，
// 不能进入 Agent 的导出协议。
type LogicalRouteFact struct {
	Capability string
	// Index 是调用方路由集合中的位置，运行时原样回传给 resolver，不解释其含义。
	Index int
}

// RouteCapacityResolver 解析一条路由的 text 容量。第二个返回值为 false 表示能力
// 解析失败或没有 text 声明，该路由不进入容量集合。
type RouteCapacityResolver func(fact LogicalRouteFact) (RouteCapacity, bool)

// LogicalRouteCapacities 从缓存路由事实里提取可用 text 路由的容量。
//
// 只有能力归一化为 text、且 resolver 能给出容量的路由才进入集合；未知能力与解析
// 失败的路由被跳过，不能按默认窗口放行。resolver 为空时无法解析任何路由，返回空
// 集合（fail closed）。
func LogicalRouteCapacities(facts []LogicalRouteFact, resolve RouteCapacityResolver) []RouteCapacity {
	if resolve == nil {
		return nil
	}
	var capacities []RouteCapacity
	for _, fact := range facts {
		if analytics.NormalizeCapability(fact.Capability) != "text" {
			continue
		}
		capacity, ok := resolve(fact)
		if !ok {
			continue
		}
		capacities = append(capacities, capacity)
	}
	return capacities
}

// LogicalRouteIntersectionBudget 先提取 text 路由容量，再取所有路由中最小的真实
// 可用输入容量。逐条求交而不是分别取最小窗口与最小输出预留，避免小窗口路由被
// 高估；没有任何可解析路由时返回 (ContextBudget{}, false)，由调用方决定是否退回
// 兜底预算。
func LogicalRouteIntersectionBudget(facts []LogicalRouteFact, resolve RouteCapacityResolver, stepOutput ...int) (ContextBudget, bool) {
	if resolve == nil {
		return ContextBudget{}, false
	}
	return RouteIntersectionBudget(LogicalRouteCapacities(facts, resolve), stepOutput...)
}
