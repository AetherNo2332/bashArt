package internal

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"bashart/backend/capability/billing/api"
)

func pi(v int64) *int64 { return &v }

func settledOrder() api.Order {
	return api.Order{
		Status:         "settled",
		UsageAvailable: true,
	}
}

// knownCostCurrency is the currency/rate fixture shared by orders that are
// expected to clear the cost currency gate.
func knownCostCurrency(o *api.Order) {
	o.CostCurrency = "USD"
	o.CostCurrencyRateMicrocredits = pi(720_000)
}

// TestAggregateMetrics_MixedKnownAndUnknown pins the income convention, the
// unknown-cost exclusion, the BPS denominators and the per-capability split.
func TestAggregateMetrics_MixedKnownAndUnknown(t *testing.T) {
	// A: settled text token, fully priced, cost = 100*2 + 20*8 = 360.
	a := settledOrder()
	a.Capability = "text"
	a.BillingMode = "token"
	a.ActualMicrocredits = 1000
	a.InputTokens, a.OutputTokens = 100, 20
	a.CostInputTokenPriceMicrocredits = pi(2)
	a.CostOutputTokenPriceMicrocredits = pi(8)
	knownCostCurrency(&a)

	// B: settled text token, output price missing -> unknown cost.
	b := settledOrder()
	b.Capability = "text"
	b.BillingMode = "token"
	b.ActualMicrocredits = 2000
	b.OutputTokens = 50
	b.CostOutputTokenPriceMicrocredits = nil

	// C: settled video per_second, 1500 ms -> 2 billed seconds, cost = 2*100.
	c := settledOrder()
	c.Capability = "video"
	c.BillingMode = "per_second"
	c.ActualMicrocredits = 1500
	c.ActualDurationMillis = 1500
	c.CostUnitPriceMicrocredits = pi(100)
	knownCostCurrency(&c)

	// D/E/F: non-settled orders carry no revenue regardless of actual charge.
	d := settledOrder()
	d.Capability, d.Status = "text", "refunded"
	d.ActualMicrocredits = 500
	e := settledOrder()
	e.Capability, e.Status = "text", "waived"
	e.ActualMicrocredits = 500
	f := settledOrder()
	f.Capability, f.Status = "text", "running"
	f.ActualMicrocredits = 0

	result, err := AggregateMetrics([]api.Order{a, b, c, d, e, f})
	if err != nil {
		t.Fatalf("aggregate metrics: %v", err)
	}

	total := result.Total
	if total.Orders != 6 || total.SettledOrders != 3 {
		t.Fatalf("orders/settled = %d/%d, want 6/3", total.Orders, total.SettledOrders)
	}
	if total.RevenueMicrocredits != 4500 {
		t.Fatalf("revenue = %d, want 4500", total.RevenueMicrocredits)
	}
	if total.KnownCostOrders != 2 || total.UnknownCostOrders != 1 {
		t.Fatalf("known/unknown = %d/%d, want 2/1", total.KnownCostOrders, total.UnknownCostOrders)
	}
	if total.CostMicrocredits != 560 {
		t.Fatalf("cost = %d, want 560", total.CostMicrocredits)
	}
	if total.ProfitMicrocredits != 1940 {
		t.Fatalf("profit = %d, want 1940", total.ProfitMicrocredits)
	}
	// margin = 1940*10000/2500 = 7760; coverage = 2*10000/3 = 6666.
	if total.ProfitMarginBPS != 7760 {
		t.Fatalf("margin bps = %d, want 7760", total.ProfitMarginBPS)
	}
	if total.CostCoverageBPS != 6666 {
		t.Fatalf("coverage bps = %d, want 6666", total.CostCoverageBPS)
	}

	if len(result.Groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(result.Groups))
	}
	if result.Groups[0].Capability != "text" || result.Groups[1].Capability != "video" {
		t.Fatalf("group order = %v, want text then video", []string{result.Groups[0].Capability, result.Groups[1].Capability})
	}
	text := result.Groups[0].OrderMetricsBucket
	if text.Orders != 5 || text.SettledOrders != 2 || text.RevenueMicrocredits != 3000 {
		t.Fatalf("text group = %+v", text)
	}
	if text.KnownCostOrders != 1 || text.UnknownCostOrders != 1 || text.CostMicrocredits != 360 {
		t.Fatalf("text cost split = %+v", text)
	}
	if text.ProfitMicrocredits != 640 || text.ProfitMarginBPS != 6400 {
		t.Fatalf("text profit/margin = %d/%d", text.ProfitMicrocredits, text.ProfitMarginBPS)
	}
	video := result.Groups[1].OrderMetricsBucket
	if video.ProfitMicrocredits != 1300 || video.CostCoverageBPS != 10000 {
		t.Fatalf("video group = %+v", video)
	}
}

// TestAggregateMetrics_EmptyWindow returns a zero total and an empty group list
// without panicking.
func TestAggregateMetrics_EmptyWindow(t *testing.T) {
	result, err := AggregateMetrics(nil)
	if err != nil {
		t.Fatalf("aggregate metrics: %v", err)
	}
	zero := api.OrderMetricsBucket{}
	if !reflect.DeepEqual(result.Total, zero) {
		t.Fatalf("empty total = %+v, want zero", result.Total)
	}
	if result.Groups != nil && len(result.Groups) != 0 {
		t.Fatalf("empty groups = %+v", result.Groups)
	}
}

// TestAggregateMetrics_AllUnknownCost keeps profit/cost at zero, counts the
// unknown orders, and leaves the zero-denominator BPS figures at 0.
func TestAggregateMetrics_AllUnknownCost(t *testing.T) {
	o := settledOrder()
	o.Capability = "text"
	o.BillingMode = "token"
	o.ActualMicrocredits = 900
	o.OutputTokens = 5
	// output price nil -> unknown.

	result, err := AggregateMetrics([]api.Order{o})
	if err != nil {
		t.Fatalf("aggregate metrics: %v", err)
	}
	total := result.Total
	if total.Orders != 1 || total.SettledOrders != 1 {
		t.Fatalf("orders/settled = %d/%d", total.Orders, total.SettledOrders)
	}
	if total.KnownCostOrders != 0 || total.UnknownCostOrders != 1 {
		t.Fatalf("known/unknown = %d/%d", total.KnownCostOrders, total.UnknownCostOrders)
	}
	if total.CostMicrocredits != 0 || total.ProfitMicrocredits != 0 {
		t.Fatalf("cost/profit = %d/%d, want zero", total.CostMicrocredits, total.ProfitMicrocredits)
	}
	if total.ProfitMarginBPS != 0 || total.CostCoverageBPS != 0 {
		t.Fatalf("bps = %d/%d, want 0/0", total.ProfitMarginBPS, total.CostCoverageBPS)
	}
}

// TestTokenCost_RequiresUsageAvailable pins that a declared settlement marks
// its usage snapshot untrusted, so its token/per-second cost is unknown.
func TestTokenCost_RequiresUsageAvailable(t *testing.T) {
	o := settledOrder()
	o.UsageAvailable = false
	o.BillingMode = "token"
	o.InputTokens, o.OutputTokens = 10, 10
	o.CostInputTokenPriceMicrocredits = pi(1)
	o.CostOutputTokenPriceMicrocredits = pi(1)

	if cost, known, err := tokenCost(o); err != nil || known || cost != 0 {
		t.Fatalf("usage-unavailable token cost = %d/%v/%v, want unknown", cost, known, err)
	}
}

// TestFixedCost_ImageIsUnknown pins that an image fixed order with no persisted
// image count (Quantity 0, legacy or unknown) stays unknown rather than being
// priced from the sale amount or filled with a default 1.
func TestFixedCost_ImageIsUnknown(t *testing.T) {
	o := settledOrder()
	o.Capability = "image"
	o.BillingMode = "fixed"
	o.CostUnitPriceMicrocredits = pi(300)

	if cost, known, err := fixedCost(o); err != nil || known || cost != 0 {
		t.Fatalf("image fixed cost = %d/%v/%v, want unknown", cost, known, err)
	}

	o.Capability = "text"
	if cost, known, err := fixedCost(o); err != nil || !known || cost != 300 {
		t.Fatalf("text fixed cost = %d/%v/%v, want 300", cost, known, err)
	}
}

// TestFixedCost_ImageKnownUsesQuantity pins that an image fixed order bills the
// persisted image count: unit price × Quantity, not a default one.
func TestFixedCost_ImageKnownUsesQuantity(t *testing.T) {
	o := settledOrder()
	o.Capability = "image"
	o.BillingMode = "fixed"
	o.Quantity = 3
	o.CostUnitPriceMicrocredits = pi(300)

	cost, known, err := fixedCost(o)
	if err != nil || !known {
		t.Fatalf("image fixed cost unknown/err, want known: %v", err)
	}
	if cost != 900 {
		t.Fatalf("image fixed cost = %d, want 900", cost)
	}
}

// TestFixedCost_ImageActualQuantityTakesPriority pins that the settle-reported
// ActualQuantity wins over the reserve-frozen Quantity when both are present.
func TestFixedCost_ImageActualQuantityTakesPriority(t *testing.T) {
	o := settledOrder()
	o.Capability = "image"
	o.BillingMode = "fixed"
	o.Quantity = 3
	o.ActualQuantity = 2
	o.CostUnitPriceMicrocredits = pi(300)

	cost, known, err := fixedCost(o)
	if err != nil || !known {
		t.Fatalf("image fixed cost unknown/err, want known: %v", err)
	}
	if cost != 600 {
		t.Fatalf("image fixed cost = %d, want 600 (actual 2 x 300)", cost)
	}
}

// TestFixedCost_ImageFallsBackToQuantity pins that an absent ActualQuantity
// (0) falls back to the reserve-frozen Quantity rather than failing closed.
func TestFixedCost_ImageFallsBackToQuantity(t *testing.T) {
	o := settledOrder()
	o.Capability = "image"
	o.BillingMode = "fixed"
	o.Quantity = 3
	o.ActualQuantity = 0
	o.CostUnitPriceMicrocredits = pi(300)

	cost, known, err := fixedCost(o)
	if err != nil || !known {
		t.Fatalf("image fixed cost unknown/err, want known: %v", err)
	}
	if cost != 900 {
		t.Fatalf("image fixed cost = %d, want 900 (fallback quantity 3 x 300)", cost)
	}
}

// TestFixedCost_ImageBothZeroIsUnknown pins that an image fixed order with
// neither quantity fact is unknown-cost: 0 must not stand in for one image.
func TestFixedCost_ImageBothZeroIsUnknown(t *testing.T) {
	o := settledOrder()
	o.Capability = "image"
	o.BillingMode = "fixed"
	o.Quantity = 0
	o.ActualQuantity = 0
	o.CostUnitPriceMicrocredits = pi(300)

	if cost, known, err := fixedCost(o); err != nil || known || cost != 0 {
		t.Fatalf("image fixed cost = %d/%v/%v, want unknown", cost, known, err)
	}
}

// TestFixedCost_NonImageIgnoresActualQuantity pins that a non-image fixed order
// still bills one request even when ActualQuantity > 0.
func TestFixedCost_NonImageIgnoresActualQuantity(t *testing.T) {
	o := settledOrder()
	o.Capability = "text"
	o.BillingMode = "fixed"
	o.Quantity = 0
	o.ActualQuantity = 5
	o.CostUnitPriceMicrocredits = pi(300)

	cost, known, err := fixedCost(o)
	if err != nil || !known {
		t.Fatalf("text fixed cost unknown/err, want known: %v", err)
	}
	if cost != 300 {
		t.Fatalf("text fixed cost = %d, want 300 (one request)", cost)
	}
}

// TestTokenCost_IgnoresActualQuantity pins that the ActualQuantity fact feeds
// only the fixed image cost; a token order still bills from its token lines.
func TestTokenCost_IgnoresActualQuantity(t *testing.T) {
	o := settledOrder()
	o.BillingMode = "token"
	o.InputTokens, o.OutputTokens = 10, 10
	o.CostInputTokenPriceMicrocredits = pi(1)
	o.CostOutputTokenPriceMicrocredits = pi(1)
	o.ActualQuantity = 5

	cost, known, err := tokenCost(o)
	if err != nil || !known {
		t.Fatalf("token cost unknown/err, want known: %v", err)
	}
	if cost != 20 {
		t.Fatalf("token cost = %d, want 20 (10 input + 10 output)", cost)
	}
}

// TestPerSecondCost_IgnoresActualQuantity pins that the ActualQuantity fact does
// not enter the per-second formula, which bills ceil(duration) x unit price.
func TestPerSecondCost_IgnoresActualQuantity(t *testing.T) {
	o := settledOrder()
	o.BillingMode = "per_second"
	o.ActualDurationMillis = 1500
	o.CostUnitPriceMicrocredits = pi(100)
	o.ActualQuantity = 5

	cost, known, err := perSecondCost(o)
	if err != nil || !known {
		t.Fatalf("per_second cost unknown/err, want known: %v", err)
	}
	if cost != 200 {
		t.Fatalf("per_second cost = %d, want 200 (2s x 100)", cost)
	}
}

// TestCostFacts_RequiresCurrencyAndRate pins the per-order currency gate: a
// known-cost order needs a non-empty currency and a positive non-nil rate.
func TestCostFacts_RequiresCurrencyAndRate(t *testing.T) {
	make := func() api.Order {
		o := settledOrder()
		o.Capability = "text"
		o.BillingMode = "token"
		o.InputTokens, o.OutputTokens = 10, 10
		o.CostInputTokenPriceMicrocredits = pi(1)
		o.CostOutputTokenPriceMicrocredits = pi(1)
		return o
	}

	// No currency at all.
	if _, known, _, err := costFacts(make()); err != nil || known {
		t.Fatalf("missing currency counted as known-cost (err=%v)", err)
	}
	// Currency present but rate nil.
	o := make()
	o.CostCurrency = "USD"
	if _, known, _, err := costFacts(o); err != nil || known {
		t.Fatalf("nil rate counted as known-cost (err=%v)", err)
	}
	// Currency present but rate non-positive.
	o.CostCurrencyRateMicrocredits = pi(0)
	if _, known, _, err := costFacts(o); err != nil || known {
		t.Fatalf("zero rate counted as known-cost (err=%v)", err)
	}
	// Valid currency and positive rate.
	o.CostCurrencyRateMicrocredits = pi(720_000)
	if cost, known, currency, err := costFacts(o); err != nil || !known || currency != "USD" || cost != 20 {
		t.Fatalf("valid currency cost = %d/%v/%q/%v, want 20/known/USD", cost, known, currency, err)
	}
}

// TestAggregateMetrics_MixedCurrencyIsNotMixed pins that orders in a second
// currency are kept out of the cost/profit totals instead of being silently
// summed; the observed currencies are still reported.
func TestAggregateMetrics_MixedCurrencyIsNotMixed(t *testing.T) {
	// Two USD orders: costs 100 and 200.
	a := settledOrder()
	a.Capability = "text"
	a.BillingMode = "fixed"
	a.ActualMicrocredits = 1000
	a.CostUnitPriceMicrocredits = pi(100)
	knownCostCurrency(&a)

	b := settledOrder()
	b.Capability = "text"
	b.BillingMode = "fixed"
	b.ActualMicrocredits = 2000
	b.CostUnitPriceMicrocredits = pi(200)
	knownCostCurrency(&b)

	// One EUR order that would otherwise be known: kept out of USD totals.
	c := settledOrder()
	c.Capability = "text"
	c.BillingMode = "fixed"
	c.ActualMicrocredits = 500
	c.CostUnitPriceMicrocredits = pi(300)
	c.CostCurrency = "EUR"
	c.CostCurrencyRateMicrocredits = pi(900_000)

	result, err := AggregateMetrics([]api.Order{a, b, c})
	if err != nil {
		t.Fatalf("aggregate metrics: %v", err)
	}
	total := result.Total
	if total.KnownCostOrders != 2 || total.UnknownCostOrders != 1 {
		t.Fatalf("known/unknown = %d/%d, want 2/1", total.KnownCostOrders, total.UnknownCostOrders)
	}
	if total.CostMicrocredits != 300 {
		t.Fatalf("cost = %d, want 300 (USD only)", total.CostMicrocredits)
	}
	// Profit = USD revenue 3000 - cost 300; the EUR settled revenue 500 still
	// counts in total revenue but not in knownCostRevenue.
	if total.ProfitMicrocredits != 2700 {
		t.Fatalf("profit = %d, want 2700", total.ProfitMicrocredits)
	}
	if !total.MixedCurrencies {
		t.Fatal("mixed flag not set")
	}
	wantCurrencies := []string{"EUR", "USD"}
	if len(total.CostCurrencies) != 2 || total.CostCurrencies[0] != wantCurrencies[0] || total.CostCurrencies[1] != wantCurrencies[1] {
		t.Fatalf("currencies = %v, want %v", total.CostCurrencies, wantCurrencies)
	}
}

// TestAggregateMetrics_ModelGroups pins the per-model breakdown: grouping by
// model_key, stable ascending order, the empty-key group, and the carried
// code/name projections.
func TestAggregateMetrics_ModelGroups(t *testing.T) {
	mk := func(modelKey, code, name string) api.Order {
		o := settledOrder()
		o.ModelKey = modelKey
		o.ModelCode = code
		o.ModelName = name
		o.ActualMicrocredits = 500
		return o
	}
	a := mk("mk-b", "code-b", "Model B")
	b := mk("mk-a", "code-a", "Model A")
	c := mk("", "", "") // no model fact forms its own empty-key group

	result, err := AggregateMetrics([]api.Order{a, b, c})
	if err != nil {
		t.Fatalf("aggregate metrics: %v", err)
	}
	if len(result.ModelGroups) != 3 {
		t.Fatalf("model groups = %d, want 3: %+v", len(result.ModelGroups), result.ModelGroups)
	}
	// Sorted by model_key ascending; empty string sorts first.
	if result.ModelGroups[0].ModelKey != "" {
		t.Fatalf("first model key = %q, want empty", result.ModelGroups[0].ModelKey)
	}
	if result.ModelGroups[1].ModelKey != "mk-a" || result.ModelGroups[1].ModelCode != "code-a" || result.ModelGroups[1].ModelName != "Model A" {
		t.Fatalf("mk-a group = %+v", result.ModelGroups[1])
	}
	if result.ModelGroups[2].ModelKey != "mk-b" {
		t.Fatalf("mk-b group = %+v", result.ModelGroups[2])
	}
	for _, group := range result.ModelGroups {
		if group.Orders != 1 {
			t.Fatalf("group %q orders = %d, want 1", group.ModelKey, group.Orders)
		}
	}
}

// TestAggregateMetrics_NegativeProfitAndZeroDenominator pins the profit and
// BPS rules when cost exceeds revenue and when denominators are zero.
func TestAggregateMetrics_NegativeProfitAndZeroDenominator(t *testing.T) {
	// Known order whose cost exceeds revenue: profit is negative.
	a := settledOrder()
	a.Capability = "text"
	a.BillingMode = "fixed"
	a.ActualMicrocredits = 100
	a.CostUnitPriceMicrocredits = pi(400)
	knownCostCurrency(&a)

	// A settled but unknown-cost order: revenue counts, BPS denominators guarded.
	b := settledOrder()
	b.Capability = "text"
	b.BillingMode = "token"
	b.ActualMicrocredits = 900

	result, err := AggregateMetrics([]api.Order{a, b})
	if err != nil {
		t.Fatalf("aggregate metrics: %v", err)
	}
	total := result.Total
	if total.KnownCostOrders != 1 || total.UnknownCostOrders != 1 {
		t.Fatalf("known/unknown = %d/%d", total.KnownCostOrders, total.UnknownCostOrders)
	}
	if total.ProfitMicrocredits != -300 {
		t.Fatalf("profit = %d, want -300", total.ProfitMicrocredits)
	}
	// Known-cost revenue = 100, profit = -300; margin must not panic or invert.
	if total.ProfitMarginBPS != -30000 {
		t.Fatalf("margin bps = %d, want -30000", total.ProfitMarginBPS)
	}
	// Coverage = 1 known / 2 settled.
	if total.CostCoverageBPS != 5000 {
		t.Fatalf("coverage bps = %d, want 5000", total.CostCoverageBPS)
	}

	// An all-empty window leaves BPS at zero with no panic.
	empty, err := AggregateMetrics(nil)
	if err != nil {
		t.Fatalf("aggregate empty metrics: %v", err)
	}
	if empty.Total.ProfitMarginBPS != 0 || empty.Total.CostCoverageBPS != 0 || len(empty.ModelGroups) != 0 {
		t.Fatalf("empty result = %+v", empty.Total)
	}
}

// TestAggregateMetrics_OverflowFailsClosed pins that int64 accumulation past
// MaxInt64 is refused with a classified error instead of wrapping.
func TestAggregateMetrics_OverflowFailsClosed(t *testing.T) {
	a := settledOrder()
	a.Capability = "text"
	a.ActualMicrocredits = math.MaxInt64
	b := settledOrder()
	b.Capability = "text"
	b.ActualMicrocredits = 1

	if _, err := AggregateMetrics([]api.Order{a, b}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("overflow aggregate err = %v, want ErrInvalidRequest", err)
	}
}

// TestOrderCost_OverflowFailsClosed pins that a token cost product past int64
// is refused instead of truncated.
func TestOrderCost_OverflowFailsClosed(t *testing.T) {
	o := settledOrder()
	o.Capability = "text"
	o.BillingMode = "token"
	o.InputTokens = math.MaxInt64
	o.CostInputTokenPriceMicrocredits = pi(2)
	knownCostCurrency(&o)

	if _, known, err := OrderCost(o); !errors.Is(err, api.ErrInvalidRequest) || known {
		t.Fatalf("overflow order cost = known %v err %v, want ErrInvalidRequest", known, err)
	}
}
