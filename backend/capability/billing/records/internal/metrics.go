// Package internal holds the pure query validation and the pure metrics
// aggregation of the billing administrator reads. This file aggregates the
// frozen order snapshots: no port, no IO, no catalog lookup, no second pricing
// table.
package internal

import (
	"math/big"
	"sort"
	"strings"

	"bashart/backend/capability/billing/api"
)

// billing-mode vocabulary, matching order/internal. The stored empty mode
// defaults to token, the same rule as the settlement state machine.
const (
	metricsModeToken     = "token"
	metricsModePerSecond = "per_second"
	metricsModeFixed     = "fixed"
)

// metricsStatusSettled is the only status whose actual charge counts as
// revenue; refunded, waived, reserved, running and uncertain orders are
// counted in Orders but contribute no revenue.
const metricsStatusSettled = "settled"

// metricsBPSDenominator is the fixed-point scale of every basis-point figure.
const metricsBPSDenominator = int64(10_000)

// aggregateBucket accumulates one metrics bucket while the orders are walked.
// The money members are big.Int zero values; an unknown-cost order never adds
// a zero line to the cost total. currencies collects the CostCurrency values
// of orders that cleared the per-order cost check; baseCurrency is the first
// such currency, and any later order on a different currency is kept out of
// the cost/profit totals instead of being silently mixed.
type aggregateBucket struct {
	orders           int64
	settled          int64
	revenue          big.Int
	knownCost        int64
	unknownCost      int64
	cost             big.Int
	knownCostRevenue big.Int
	currencies       map[string]struct{}
	baseCurrency     string
}

// add folds one order into the bucket following the income and cost
// conventions documented on api.OrderMetricsBucket.
func (b *aggregateBucket) add(order api.Order) {
	b.orders++
	if order.Status != metricsStatusSettled {
		return
	}
	b.settled++
	b.revenue.Add(&b.revenue, big.NewInt(order.ActualMicrocredits))

	cost, known, currency := costFacts(order)
	if !known {
		b.unknownCost++
		return
	}
	if b.currencies == nil {
		b.currencies = make(map[string]struct{})
	}
	b.currencies[currency] = struct{}{}
	// A second currency must never be summed with the base one: the non-base
	// order counts as unknown-cost and stays out of cost/profit totals.
	if b.baseCurrency != "" && currency != b.baseCurrency {
		b.unknownCost++
		return
	}
	b.baseCurrency = currency
	b.knownCost++
	b.cost.Add(&b.cost, cost)
	b.knownCostRevenue.Add(&b.knownCostRevenue, big.NewInt(order.ActualMicrocredits))
}

// finalize derives the ratios and projects the accumulator onto the contract
// bucket. A zero denominator yields BPS 0; the projection never panics on an
// empty window.
func (b *aggregateBucket) finalize() api.OrderMetricsBucket {
	profit := new(big.Int).Sub(&b.knownCostRevenue, &b.cost)

	profitMarginBPS := int64(0)
	if b.knownCostRevenue.Sign() > 0 {
		scaled := new(big.Int).Mul(profit, big.NewInt(metricsBPSDenominator))
		profitMarginBPS = scaled.Quo(scaled, &b.knownCostRevenue).Int64()
	}

	costCoverageBPS := int64(0)
	if b.settled > 0 {
		scaled := big.NewInt(b.knownCost * metricsBPSDenominator)
		costCoverageBPS = scaled.Quo(scaled, big.NewInt(b.settled)).Int64()
	}

	currencies := make([]string, 0, len(b.currencies))
	for currency := range b.currencies {
		currencies = append(currencies, currency)
	}
	sort.Strings(currencies)
	if len(currencies) == 0 {
		currencies = nil
	}

	return api.OrderMetricsBucket{
		Orders:              b.orders,
		SettledOrders:       b.settled,
		RevenueMicrocredits: b.revenue,
		KnownCostOrders:     b.knownCost,
		UnknownCostOrders:   b.unknownCost,
		CostMicrocredits:    b.cost,
		ProfitMicrocredits:  *profit,
		ProfitMarginBPS:     profitMarginBPS,
		CostCoverageBPS:     costCoverageBPS,
		CostCurrencies:      currencies,
		MixedCurrencies:     len(currencies) > 1,
	}
}

// AggregateMetrics walks the orders once, accumulating the total bucket, one
// bucket per capability and one bucket per model key. Groups are sorted by
// capability name; model groups are sorted by model key (an empty model key
// forms its own group). An empty input yields a zero total and empty lists.
func AggregateMetrics(orders []api.Order) api.OrderMetricsResult {
	total := &aggregateBucket{}
	byCapability := make(map[string]*aggregateBucket)
	byModel := make(map[string]*aggregateBucket)
	modelMeta := make(map[string]api.Order)

	for _, order := range orders {
		total.add(order)
		capability := strings.TrimSpace(order.Capability)
		group, ok := byCapability[capability]
		if !ok {
			group = &aggregateBucket{}
			byCapability[capability] = group
		}
		group.add(order)

		modelKey := strings.TrimSpace(order.ModelKey)
		mgroup, ok := byModel[modelKey]
		if !ok {
			mgroup = &aggregateBucket{}
			byModel[modelKey] = mgroup
			modelMeta[modelKey] = order
		} else if modelMeta[modelKey].ModelCode == "" && order.ModelCode != "" {
			modelMeta[modelKey] = order
		}
		mgroup.add(order)
	}

	groups := make([]api.OrderMetricsGroup, 0, len(byCapability))
	for capability, group := range byCapability {
		groups = append(groups, api.OrderMetricsGroup{
			Capability:         capability,
			OrderMetricsBucket: group.finalize(),
		})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Capability < groups[j].Capability })

	modelGroups := make([]api.OrderMetricsModelGroup, 0, len(byModel))
	for modelKey, group := range byModel {
		meta := modelMeta[modelKey]
		modelGroups = append(modelGroups, api.OrderMetricsModelGroup{
			ModelKey:           modelKey,
			ModelCode:          meta.ModelCode,
			ModelName:          meta.ModelName,
			OrderMetricsBucket: group.finalize(),
		})
	}
	sort.Slice(modelGroups, func(i, j int) bool { return modelGroups[i].ModelKey < modelGroups[j].ModelKey })

	return api.OrderMetricsResult{
		Total:       total.finalize(),
		Groups:      groups,
		ModelGroups: modelGroups,
	}
}

// OrderCost recomputes the frozen upstream cost of one order following the
// same per-order rules as the metrics aggregation: currency/rate gate then
// mode dispatch. The second return is false when the order is unknown-cost
// (missing currency/rate, cost line or usage fact); unknown returns nil and
// never stands in for 0 or re-prices from the current catalog. This is the
// single source of the per-order cost used both by AggregateMetrics and by the
// single-order read projections.
func OrderCost(order api.Order) (*big.Int, bool) {
	if !costCurrencyKnown(order) {
		return nil, false
	}
	cost, known := orderCost(order)
	if !known {
		return nil, false
	}
	return cost, true
}

// costFacts recomputes the frozen upstream cost of one order and returns the
// currency the cost is denominated in. The third return is non-empty only
// when the order clears the per-order cost check (see costCurrencyKnown and
// orderCost); a missing currency or rate, a missing cost line or a missing
// usage fact makes the order unknown-cost, never a zero-cost line.
func costFacts(order api.Order) (cost *big.Int, known bool, currency string) {
	cost, known = OrderCost(order)
	if !known {
		return nil, false, ""
	}
	return cost, true, strings.TrimSpace(order.CostCurrency)
}

// costCurrencyKnown verifies the cost currency/rate facts are present. The
// frozen cost prices are already final microcredits, so the rate is never
// applied to convert a second time; it is the verifiability of the cost unit
// that matters. An empty currency or a missing/non-positive rate leaves the
// cost unit unverifiable, so the order is unknown-cost (no zero-rate stand-in).
func costCurrencyKnown(order api.Order) bool {
	if strings.TrimSpace(order.CostCurrency) == "" {
		return false
	}
	return order.CostCurrencyRateMicrocredits != nil && *order.CostCurrencyRateMicrocredits > 0
}

// orderCost recomputes the frozen upstream cost of one order from its usage and
// the WS3 cost snapshot. The second return is false when the snapshot lacks a
// required cost line or the order lacks the usage fact its mode needs; such an
// order is unknown-cost, never a zero-cost line. The cost currency/rate gate is
// applied by costFacts before this dispatch runs.
//
// The cost uses the frozen upstream per-unit price × the frozen usage count.
// The sale multiplier (MultiplierBPS) is the platform markup and is not
// reapplied to cost; any model-tier cost adjustment belongs to the CostSource
// before the snapshot freezes.
func orderCost(order api.Order) (cost *big.Int, known bool) {
	mode := strings.TrimSpace(order.BillingMode)
	if mode == "" {
		mode = metricsModeToken
	}
	switch mode {
	case metricsModeToken:
		return tokenCost(order)
	case metricsModePerSecond:
		return perSecondCost(order)
	case metricsModeFixed:
		return fixedCost(order)
	default:
		return nil, false
	}
}

// tokenCost recomputes the token upstream cost. Video bills output tokens only;
// every other capability uses all four tiers with the billable input floored
// at zero. A tier that measured no usage does not need a price line.
func tokenCost(order api.Order) (*big.Int, bool) {
	// A declared settlement (operator-declared settle or restore-charge) marks
	// the usage snapshot untrusted: the token counts behind a bypassed formula
	// must not drive a cost figure.
	if !order.UsageAvailable {
		return nil, false
	}

	if order.Capability == "video" {
		if order.OutputTokens == 0 {
			return new(big.Int), true
		}
		if order.CostOutputTokenPriceMicrocredits == nil {
			return nil, false
		}
		return mulTokens(big.NewInt(order.OutputTokens), big.NewInt(*order.CostOutputTokenPriceMicrocredits)), true
	}

	billableInput := order.InputTokens - order.CachedTokens - order.CacheWriteTokens
	if billableInput < 0 {
		billableInput = 0
	}

	total := new(big.Int)
	if order.OutputTokens > 0 {
		if order.CostOutputTokenPriceMicrocredits == nil {
			return nil, false
		}
		total.Add(total, mulTokens(big.NewInt(order.OutputTokens), big.NewInt(*order.CostOutputTokenPriceMicrocredits)))
	}
	if billableInput > 0 {
		if order.CostInputTokenPriceMicrocredits == nil {
			return nil, false
		}
		total.Add(total, mulTokens(big.NewInt(billableInput), big.NewInt(*order.CostInputTokenPriceMicrocredits)))
	}
	if order.CachedTokens > 0 {
		if order.CostCachedTokenPriceMicrocredits == nil {
			return nil, false
		}
		total.Add(total, mulTokens(big.NewInt(order.CachedTokens), big.NewInt(*order.CostCachedTokenPriceMicrocredits)))
	}
	if order.CacheWriteTokens > 0 {
		if order.CostCacheWriteTokenPriceMicrocredits == nil {
			return nil, false
		}
		total.Add(total, mulTokens(big.NewInt(order.CacheWriteTokens), big.NewInt(*order.CostCacheWriteTokenPriceMicrocredits)))
	}
	return total, true
}

// perSecondCost recomputes the per-second upstream cost: billed seconds (ceil
// of the millisecond duration) × the frozen cost unit price. A non-positive
// duration is a missing usage fact, not a zero-second charge.
func perSecondCost(order api.Order) (*big.Int, bool) {
	if !order.UsageAvailable {
		return nil, false
	}
	if order.ActualDurationMillis <= 0 || order.CostUnitPriceMicrocredits == nil {
		return nil, false
	}
	seconds := ceilSeconds(order.ActualDurationMillis)
	return mulTokens(big.NewInt(seconds), big.NewInt(*order.CostUnitPriceMicrocredits)), true
}

// fixedCost recomputes the fixed upstream cost: unit price × billable quantity.
// Every non-image capability bills one request (fixed quantity 1, matching the
// legacy repository's SnapshotCost fixed default). Image fixed orders bill by
// the delivered image count: the settle-reported ActualQuantity takes priority,
// and when it is 0 (not provided) the cost falls back to the reserve-frozen
// Quantity. The order is unknown-cost when both are 0 (not provided / unknown) —
// 0 must not stand in for one image, and the cost must not be inferred from the
// sale amount. Token and per_second costs do not read either quantity.
func fixedCost(order api.Order) (*big.Int, bool) {
	if order.CostUnitPriceMicrocredits == nil {
		return nil, false
	}
	if order.Capability == "image" {
		qty := order.ActualQuantity
		if qty <= 0 {
			qty = order.Quantity
		}
		if qty <= 0 {
			return nil, false
		}
		return mulTokens(big.NewInt(qty), big.NewInt(*order.CostUnitPriceMicrocredits)), true
	}
	return big.NewInt(*order.CostUnitPriceMicrocredits), true
}

// mulTokens multiplies a token/quantity count by a frozen unit price. A nil
// price must have been rejected by the caller; this helper keeps the product
// allocation in one place.
func mulTokens(count *big.Int, unitPrice *big.Int) *big.Int {
	return new(big.Int).Mul(count, unitPrice)
}

// ceilSeconds mirrors pricing.CeilSeconds: milliseconds rounded up to whole
// seconds, quotient/remainder form so a duration near MaxInt64 cannot overflow
// int64. It is a local read-only copy to avoid a new records→pricing same-domain
// DAG edge; the rounding rule's single source remains pricing.CeilSeconds.
func ceilSeconds(millis int64) int64 {
	if millis <= 0 {
		return 0
	}
	seconds := millis / 1000
	if millis%1000 != 0 {
		seconds++
	}
	return seconds
}
