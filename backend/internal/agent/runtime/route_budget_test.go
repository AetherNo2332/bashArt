package runtime

import (
	"slices"
	"testing"

	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

func routeFact(capability string, index int) LogicalRouteFact {
	return LogicalRouteFact{Capability: capability, Index: index}
}

// capacityResolver 按路由位置返回容量；nil 表示该路由无法解析出 text 声明。
func capacityResolver(capacities map[int]*RouteCapacity) RouteCapacityResolver {
	return func(fact LogicalRouteFact) (RouteCapacity, bool) {
		capacity, ok := capacities[fact.Index]
		if !ok || capacity == nil {
			return RouteCapacity{}, false
		}
		return *capacity, true
	}
}

func TestLogicalRouteCapacitiesFiltersTextAndSkipsUnresolved(t *testing.T) {
	facts := []LogicalRouteFact{
		routeFact("text", 0),
		routeFact("image", 1),
		routeFact(" TEXT ", 2),
		routeFact("text", 3),
		routeFact("text", 4),
	}
	calls := 0
	resolve := func(fact LogicalRouteFact) (RouteCapacity, bool) {
		calls++
		switch fact.Index {
		case 0:
			return RouteCapacity{ContextWindowTokens: 128_000, MaxOutputTokens: 8_192}, true
		case 2:
			return RouteCapacity{ContextWindowTokens: 64_000, MaxOutputTokens: 4_000}, true
		default:
			return RouteCapacity{}, false
		}
	}
	want := []RouteCapacity{
		{ContextWindowTokens: 128_000, MaxOutputTokens: 8_192},
		{ContextWindowTokens: 64_000, MaxOutputTokens: 4_000},
	}
	if got := LogicalRouteCapacities(facts, resolve); !slices.Equal(got, want) {
		t.Fatalf("capacities = %+v, want %+v", got, want)
	}
	// 非 text 路由在解析前被过滤，只有 text 路由调用 resolver。
	if calls != 4 {
		t.Fatalf("resolver calls = %d, want 4 text routes", calls)
	}
}

func TestLogicalRouteCapacitiesWithoutResolverFailsClosed(t *testing.T) {
	facts := []LogicalRouteFact{routeFact("text", 0)}
	if got := LogicalRouteCapacities(facts, nil); len(got) != 0 {
		t.Fatalf("capacities without a resolver = %+v, want empty", got)
	}
	if budget, ok := LogicalRouteIntersectionBudget(facts, nil); ok || budget != (ContextBudget{}) {
		t.Fatalf("budget without a resolver = %+v/%v, want zero/false", budget, ok)
	}
}

func TestLogicalRouteIntersectionBudgetUsesPerRouteInputCapacity(t *testing.T) {
	facts := []LogicalRouteFact{routeFact("text", 0), routeFact("text", 1)}
	small := RouteCapacity{ContextWindowTokens: 512_000, MaxOutputTokens: 64_000}
	large := RouteCapacity{ContextWindowTokens: 1_000_000, MaxOutputTokens: 16_000}
	resolve := capacityResolver(map[int]*RouteCapacity{0: &small, 1: &large})

	budget, ok := LogicalRouteIntersectionBudget(facts, resolve)
	if !ok {
		t.Fatal("two declared text routes must produce a budget")
	}
	const smallestRouteCapacity = 512_000 - 64_000 - 20_480 // overhead(512k) = 512000/25
	if budget.InputBudgetTokens != smallestRouteCapacity {
		t.Fatalf("input budget = %d, want %d (the smallest route's capacity)", budget.InputBudgetTokens, smallestRouteCapacity)
	}
	if budget.ContextWindowTokens != 512_000 || budget.ReservedOutputTokens != 64_000 || budget.MaxOutputTokens != 16_000 {
		t.Fatalf("budget must come from the constraining route, got %+v", budget)
	}
	if budget.Source != "logical-route-intersection" || !budget.Configured {
		t.Fatalf("source/configured = %q/%v", budget.Source, budget.Configured)
	}
	reversed, okReversed := LogicalRouteIntersectionBudget([]LogicalRouteFact{routeFact("text", 1), routeFact("text", 0)}, resolve)
	if !okReversed || reversed != budget {
		t.Fatalf("route order changed the budget: %+v vs %+v", budget, reversed)
	}
}

func TestLogicalRouteIntersectionBudgetSingleRouteMatchesDirectBudget(t *testing.T) {
	capacity := RouteCapacity{ContextWindowTokens: 128_000, MaxOutputTokens: 8_192}
	budget, ok := LogicalRouteIntersectionBudget(
		[]LogicalRouteFact{routeFact("text", 0)},
		capacityResolver(map[int]*RouteCapacity{0: &capacity}),
	)
	if !ok {
		t.Fatal("one declared text route must produce a budget")
	}
	want := BudgetFor(128_000, 8_192, "logical-route-intersection")
	if budget != want {
		t.Fatalf("single-route budget = %+v, want %+v", budget, want)
	}
}

func TestLogicalRouteIntersectionBudgetStepOutputCapsReserve(t *testing.T) {
	facts := []LogicalRouteFact{routeFact("text", 0)}
	capacity := RouteCapacity{ContextWindowTokens: 128_000, MaxOutputTokens: 16_000}
	resolve := capacityResolver(map[int]*RouteCapacity{0: &capacity})

	budget, ok := LogicalRouteIntersectionBudget(facts, resolve, 4_096)
	if !ok {
		t.Fatal("capped route must produce a budget")
	}
	if budget.MaxOutputTokens != 4_096 || budget.ReservedOutputTokens != 4_096 {
		t.Fatalf("step output cap not applied: %+v", budget)
	}
	if budget.InputBudgetTokens != 128_000-4_096-5_120 {
		t.Fatalf("input budget = %d, want %d", budget.InputBudgetTokens, 128_000-4_096-5_120)
	}
	// A step ceiling above the route declaration must not raise the reserve.
	wide, _ := LogicalRouteIntersectionBudget(facts, resolve, 65_536)
	if wide.MaxOutputTokens != 16_000 {
		t.Fatalf("step ceiling raised the reserve to %d", wide.MaxOutputTokens)
	}
	// Non-positive step ceilings keep the declared reserve.
	uncapped, _ := LogicalRouteIntersectionBudget(facts, resolve)
	for _, step := range []int{0, -1} {
		got, _ := LogicalRouteIntersectionBudget(facts, resolve, step)
		if got != uncapped {
			t.Fatalf("step %d changed the budget: %+v vs %+v", step, got, uncapped)
		}
	}
}

func TestLogicalRouteIntersectionBudgetEmptyRoutesAndMissingCapacity(t *testing.T) {
	always := func(LogicalRouteFact) (RouteCapacity, bool) {
		return RouteCapacity{ContextWindowTokens: 128_000, MaxOutputTokens: 8_192}, true
	}
	for _, facts := range [][]LogicalRouteFact{nil, {}} {
		if got := LogicalRouteCapacities(facts, always); len(got) != 0 {
			t.Fatalf("capacities for empty routes = %+v, want empty", got)
		}
		if budget, ok := LogicalRouteIntersectionBudget(facts, always); ok || budget != (ContextBudget{}) {
			t.Fatalf("budget for empty routes = %+v/%v, want zero/false", budget, ok)
		}
	}

	facts := []LogicalRouteFact{
		routeFact("image", 0),
		routeFact("text", 1),
		routeFact("text", 2),
	}
	windowless := RouteCapacity{ContextWindowTokens: 0, MaxOutputTokens: 1_000}
	resolve := capacityResolver(map[int]*RouteCapacity{
		0: {ContextWindowTokens: 1_000_000, MaxOutputTokens: 64_000},
		1: &windowless,
		2: nil,
	})
	got := LogicalRouteCapacities(facts, resolve)
	if len(got) != 1 || got[0] != windowless {
		t.Fatalf("capacities = %+v, want the single window-less text route", got)
	}
	if budget, ok := LogicalRouteIntersectionBudget(facts, resolve); ok || budget != (ContextBudget{}) {
		t.Fatalf("routes without a declared window = %+v/%v, want zero/false", budget, ok)
	}
}

func TestLogicalRouteIntersectionBudgetWindowBounds(t *testing.T) {
	below := RouteCapacity{ContextWindowTokens: MinContextWindowTokens - 1, MaxOutputTokens: 1_000}
	if budget, ok := LogicalRouteIntersectionBudget(
		[]LogicalRouteFact{routeFact("text", 0)},
		capacityResolver(map[int]*RouteCapacity{0: &below}),
	); ok || budget != (ContextBudget{}) {
		t.Fatalf("window below the minimum = %+v/%v, want zero/false", budget, ok)
	}

	floor := RouteCapacity{ContextWindowTokens: MinContextWindowTokens, MaxOutputTokens: 1_000}
	budget, ok := LogicalRouteIntersectionBudget(
		[]LogicalRouteFact{routeFact("text", 0)},
		capacityResolver(map[int]*RouteCapacity{0: &floor}),
	)
	if !ok {
		t.Fatal("minimum declared window must still produce a budget")
	}
	if budget.InputBudgetTokens < MinInputTokens {
		t.Fatalf("input budget %d fell below the floor %d", budget.InputBudgetTokens, MinInputTokens)
	}
	if got := budget.ContextWindowTokens - budget.ReservedOutputTokens - budget.OverheadTokens; got != budget.InputBudgetTokens {
		t.Fatalf("budget is inconsistent: %d != %d", got, budget.InputBudgetTokens)
	}

	oversized := RouteCapacity{ContextWindowTokens: MaxContextWindowTokens + 1, MaxOutputTokens: 1_000}
	budget, ok = LogicalRouteIntersectionBudget(
		[]LogicalRouteFact{routeFact("text", 0)},
		capacityResolver(map[int]*RouteCapacity{0: &oversized}),
	)
	if !ok {
		t.Fatal("out-of-range window must fall back instead of rejecting the route")
	}
	if budget.ContextWindowTokens != DefaultContextWindowTokens || budget.Configured {
		t.Fatalf("out-of-range window = %+v, want unconfigured default", budget)
	}
}

// TestLogicalRouteFactsMapCachedRoutes 固化 bootstrap 适配形态：缓存路由只映射成
// 能力事实与位置，渠道模型解析留在调用方闭包里，供后续删除 bootstrap 包装使用。
func TestLogicalRouteFactsMapCachedRoutes(t *testing.T) {
	routes := []logicalmodel.CachedLogicalRoute{
		{
			CapabilitySpec: logicalmodel.CapabilitySpec{Version: 1, Capability: "text"},
			ChannelModel:   model.ChannelModel{ModelKey: "small"},
		},
		{
			CapabilitySpec: logicalmodel.CapabilitySpec{Version: 1, Capability: "text"},
			ChannelModel:   model.ChannelModel{ModelKey: "large"},
		},
	}
	facts := make([]LogicalRouteFact, len(routes))
	for index, route := range routes {
		facts[index] = LogicalRouteFact{Capability: route.CapabilitySpec.Capability, Index: index}
	}
	capacities := map[string]RouteCapacity{
		"small": {ContextWindowTokens: 512_000, MaxOutputTokens: 64_000},
		"large": {ContextWindowTokens: 1_000_000, MaxOutputTokens: 16_000},
	}
	resolve := func(fact LogicalRouteFact) (RouteCapacity, bool) {
		capacity, ok := capacities[routes[fact.Index].ChannelModel.ModelKey]
		return capacity, ok
	}
	budget, ok := LogicalRouteIntersectionBudget(facts, resolve)
	if !ok || budget.InputBudgetTokens != 512_000-64_000-20_480 {
		t.Fatalf("mapped budget = %+v/%v", budget, ok)
	}
}
