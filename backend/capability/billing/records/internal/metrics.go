// Package internal holds the pure query validation and the pure metrics
// aggregation of the billing administrator reads. This file aggregates the
// frozen order snapshots: no port, no IO, no catalog lookup, no second pricing
// table. Every money amount is int64 microcredits; arithmetic that can overflow
// is checked and fails closed.
package internal

import (
	"fmt"
	"math"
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
// money members start at zero; an unknown-cost order never adds a zero line to
// the cost total. currencies collects the CostCurrency values of orders that
// cleared the per-order cost check; baseCurrency is the first such currency,
// and any later order on a different currency is kept out of the cost/profit
// totals instead of being silently mixed.
type aggregateBucket struct {
	orders           int64
	settled          int64
	revenue          int64
	knownCost        int64
	unknownCost      int64
	cost             int64
	knownCostRevenue int64
	currencies       map[string]struct{}
	baseCurrency     string
}

// add folds one order into the bucket following the income and cost
// conventions documented on api.OrderMetricsBucket.
func (b *aggregateBucket) add(order api.Order) error {
	b.orders++
	if order.Status != metricsStatusSettled {
		return nil
	}
	b.settled++
	revenue, err := checkedAdd(b.revenue, order.ActualMicrocredits)
	if err != nil {
		return err
	}
	b.revenue = revenue

	cost, known, currency, err := costFacts(order)
	if err != nil {
		return err
	}
	if !known {
		b.unknownCost++
		return nil
	}
	if b.currencies == nil {
		b.currencies = make(map[string]struct{})
	}
	b.currencies[currency] = struct{}{}
	// A second currency must never be summed with the base one: the non-base
	// order counts as unknown-cost and stays out of cost/profit totals.
	if b.baseCurrency != "" && currency != b.baseCurrency {
		b.unknownCost++
		return nil
	}
	b.baseCurrency = currency
	b.knownCost++
	costTotal, err := checkedAdd(b.cost, cost)
	if err != nil {
		return err
	}
	b.cost = costTotal
	knownRevenue, err := checkedAdd(b.knownCostRevenue, order.ActualMicrocredits)
	if err != nil {
		return err
	}
	b.knownCostRevenue = knownRevenue
	return nil
}

// finalize derives the ratios and projects the accumulator onto the contract
// bucket. A zero denominator yields BPS 0; the projection never panics on an
// empty window. Any int64 overflow fails closed.
func (b *aggregateBucket) finalize() (api.OrderMetricsBucket, error) {
	profit, err := checkedSub(b.knownCostRevenue, b.cost)
	if err != nil {
		return api.OrderMetricsBucket{}, err
	}

	profitMarginBPS := int64(0)
	if b.knownCostRevenue > 0 {
		scaled, err := checkedMul(profit, metricsBPSDenominator)
		if err != nil {
			return api.OrderMetricsBucket{}, err
		}
		profitMarginBPS = scaled / b.knownCostRevenue
	}

	costCoverageBPS := int64(0)
	if b.settled > 0 {
		scaled, err := checkedMul(b.knownCost, metricsBPSDenominator)
		if err != nil {
			return api.OrderMetricsBucket{}, err
		}
		costCoverageBPS = scaled / b.settled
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
		ProfitMicrocredits:  profit,
		ProfitMarginBPS:     profitMarginBPS,
		CostCoverageBPS:     costCoverageBPS,
		CostCurrencies:      currencies,
		MixedCurrencies:     len(currencies) > 1,
	}, nil
}

// AggregateMetrics walks the orders once, accumulating the total bucket, one
// bucket per capability and one bucket per model key. Groups are sorted by
// capability name; model groups are sorted by model key (an empty model key
// forms its own group). An empty input yields a zero total and empty lists.
func AggregateMetrics(orders []api.Order) (api.OrderMetricsResult, error) {
	total := &aggregateBucket{}
	byCapability := make(map[string]*aggregateBucket)
	byModel := make(map[string]*aggregateBucket)
	modelMeta := make(map[string]api.Order)

	for _, order := range orders {
		if err := total.add(order); err != nil {
			return api.OrderMetricsResult{}, err
		}
		capability := strings.TrimSpace(order.Capability)
		group, ok := byCapability[capability]
		if !ok {
			group = &aggregateBucket{}
			byCapability[capability] = group
		}
		if err := group.add(order); err != nil {
			return api.OrderMetricsResult{}, err
		}

		modelKey := strings.TrimSpace(order.ModelKey)
		mgroup, ok := byModel[modelKey]
		if !ok {
			mgroup = &aggregateBucket{}
			byModel[modelKey] = mgroup
			modelMeta[modelKey] = order
		} else if modelMeta[modelKey].ModelCode == "" && order.ModelCode != "" {
			modelMeta[modelKey] = order
		}
		if err := mgroup.add(order); err != nil {
			return api.OrderMetricsResult{}, err
		}
	}

	groups := make([]api.OrderMetricsGroup, 0, len(byCapability))
	for capability, group := range byCapability {
		bucket, err := group.finalize()
		if err != nil {
			return api.OrderMetricsResult{}, err
		}
		groups = append(groups, api.OrderMetricsGroup{
			Capability:         capability,
			OrderMetricsBucket: bucket,
		})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Capability < groups[j].Capability })

	modelGroups := make([]api.OrderMetricsModelGroup, 0, len(byModel))
	for modelKey, group := range byModel {
		meta := modelMeta[modelKey]
		bucket, err := group.finalize()
		if err != nil {
			return api.OrderMetricsResult{}, err
		}
		modelGroups = append(modelGroups, api.OrderMetricsModelGroup{
			ModelKey:           modelKey,
			ModelCode:          meta.ModelCode,
			ModelName:          meta.ModelName,
			OrderMetricsBucket: bucket,
		})
	}
	sort.Slice(modelGroups, func(i, j int) bool { return modelGroups[i].ModelKey < modelGroups[j].ModelKey })

	totalBucket, err := total.finalize()
	if err != nil {
		return api.OrderMetricsResult{}, err
	}
	return api.OrderMetricsResult{
		Total:       totalBucket,
		Groups:      groups,
		ModelGroups: modelGroups,
	}, nil
}

// OrderCost recomputes the frozen upstream cost of one order following the
// same per-order rules as the metrics aggregation: currency/rate gate then
// mode dispatch. The second return is false when the order is unknown-cost
// (missing currency/rate, cost line or usage fact); unknown returns 0 and
// never stands in for 0 or re-prices from the current catalog. This is the
// single source of the per-order cost used both by AggregateMetrics and by the
// single-order read projections.
func OrderCost(order api.Order) (int64, bool, error) {
	if !costCurrencyKnown(order) {
		return 0, false, nil
	}
	cost, known, err := orderCost(order)
	if err != nil {
		return 0, false, err
	}
	if !known {
		return 0, false, nil
	}
	return cost, true, nil
}

// costFacts recomputes the frozen upstream cost of one order and returns the
// currency the cost is denominated in. The third return is non-empty only
// when the order clears the per-order cost check (see costCurrencyKnown and
// orderCost); a missing currency or rate, a missing cost line or a missing
// usage fact makes the order unknown-cost, never a zero-cost line.
func costFacts(order api.Order) (cost int64, known bool, currency string, err error) {
	cost, known, err = OrderCost(order)
	if err != nil || !known {
		return 0, false, "", err
	}
	return cost, true, strings.TrimSpace(order.CostCurrency), nil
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
func orderCost(order api.Order) (cost int64, known bool, err error) {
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
		return 0, false, nil
	}
}

// tokenCost recomputes the token upstream cost. Video bills output tokens only;
// every other capability uses all four tiers with the billable input floored
// at zero. A tier that measured no usage does not need a price line.
func tokenCost(order api.Order) (int64, bool, error) {
	// A declared settlement (operator-declared settle or restore-charge) marks
	// the usage snapshot untrusted: the token counts behind a bypassed formula
	// must not drive a cost figure.
	if !order.UsageAvailable {
		return 0, false, nil
	}

	if order.Capability == "video" {
		if order.OutputTokens == 0 {
			return 0, true, nil
		}
		if order.CostOutputTokenPriceMicrocredits == nil {
			return 0, false, nil
		}
		cost, err := mulTokens(order.OutputTokens, *order.CostOutputTokenPriceMicrocredits)
		if err != nil {
			return 0, false, err
		}
		return cost, true, nil
	}

	billableInput, err := checkedSub(order.InputTokens, order.CachedTokens)
	if err != nil {
		return 0, false, err
	}
	billableInput, err = checkedSub(billableInput, order.CacheWriteTokens)
	if err != nil {
		return 0, false, err
	}
	if billableInput < 0 {
		billableInput = 0
	}

	var total int64
	if order.OutputTokens > 0 {
		if order.CostOutputTokenPriceMicrocredits == nil {
			return 0, false, nil
		}
		line, err := mulTokens(order.OutputTokens, *order.CostOutputTokenPriceMicrocredits)
		if err != nil {
			return 0, false, err
		}
		if total, err = checkedAdd(total, line); err != nil {
			return 0, false, err
		}
	}
	if billableInput > 0 {
		if order.CostInputTokenPriceMicrocredits == nil {
			return 0, false, nil
		}
		line, err := mulTokens(billableInput, *order.CostInputTokenPriceMicrocredits)
		if err != nil {
			return 0, false, err
		}
		if total, err = checkedAdd(total, line); err != nil {
			return 0, false, err
		}
	}
	if order.CachedTokens > 0 {
		if order.CostCachedTokenPriceMicrocredits == nil {
			return 0, false, nil
		}
		line, err := mulTokens(order.CachedTokens, *order.CostCachedTokenPriceMicrocredits)
		if err != nil {
			return 0, false, err
		}
		if total, err = checkedAdd(total, line); err != nil {
			return 0, false, err
		}
	}
	if order.CacheWriteTokens > 0 {
		if order.CostCacheWriteTokenPriceMicrocredits == nil {
			return 0, false, nil
		}
		line, err := mulTokens(order.CacheWriteTokens, *order.CostCacheWriteTokenPriceMicrocredits)
		if err != nil {
			return 0, false, err
		}
		if total, err = checkedAdd(total, line); err != nil {
			return 0, false, err
		}
	}
	return total, true, nil
}

// perSecondCost recomputes the per-second upstream cost: billed seconds (ceil
// of the millisecond duration) × the frozen cost unit price. A non-positive
// duration is a missing usage fact, not a zero-second charge.
func perSecondCost(order api.Order) (int64, bool, error) {
	if !order.UsageAvailable {
		return 0, false, nil
	}
	if order.ActualDurationMillis <= 0 || order.CostUnitPriceMicrocredits == nil {
		return 0, false, nil
	}
	seconds := ceilSeconds(order.ActualDurationMillis)
	cost, err := mulTokens(seconds, *order.CostUnitPriceMicrocredits)
	if err != nil {
		return 0, false, err
	}
	return cost, true, nil
}

// fixedCost recomputes the fixed upstream cost: unit price × billable quantity.
// Every non-image capability bills one request (fixed quantity 1, matching the
// legacy repository's SnapshotCost fixed default). Image fixed orders bill by
// the delivered image count: the settle-reported ActualQuantity takes priority,
// and when it is 0 (not provided) the cost falls back to the reserve-frozen
// Quantity. The order is unknown-cost when both are 0 (not provided / unknown) —
// 0 must not stand in for one image, and the cost must not be inferred from the
// sale amount. Token and per_second costs do not read either quantity.
func fixedCost(order api.Order) (int64, bool, error) {
	if order.CostUnitPriceMicrocredits == nil {
		return 0, false, nil
	}
	if order.Capability == "image" {
		qty := order.ActualQuantity
		if qty <= 0 {
			qty = order.Quantity
		}
		if qty <= 0 {
			return 0, false, nil
		}
		cost, err := mulTokens(qty, *order.CostUnitPriceMicrocredits)
		if err != nil {
			return 0, false, err
		}
		return cost, true, nil
	}
	return *order.CostUnitPriceMicrocredits, true, nil
}

// mulTokens multiplies a token/quantity count by a frozen unit price, failing
// closed on int64 overflow.
func mulTokens(count, unitPrice int64) (int64, error) {
	return checkedMul(count, unitPrice)
}

// metricsOverflowError wraps api.ErrInvalidRequest with a fail-closed overflow
// classification: a value that cannot be represented as int64 is never silently
// truncated.
func metricsOverflowError(operation string) error {
	return fmt.Errorf("%w: %s exceeds int64 microcredit range", api.ErrInvalidRequest, operation)
}

// checkedMul multiplies two int64 values and fails closed on overflow.
func checkedMul(a, b int64) (int64, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	if a == math.MinInt64 || b == math.MinInt64 {
		return 0, metricsOverflowError("checked multiplication")
	}
	if (a > 0) == (b > 0) {
		if a > 0 {
			if b > math.MaxInt64/a {
				return 0, metricsOverflowError("checked multiplication")
			}
		} else {
			if (-a) > math.MaxInt64/(-b) {
				return 0, metricsOverflowError("checked multiplication")
			}
		}
	} else if a > 0 {
		if b < math.MinInt64/a {
			return 0, metricsOverflowError("checked multiplication")
		}
	} else {
		if a < math.MinInt64/b {
			return 0, metricsOverflowError("checked multiplication")
		}
	}
	return a * b, nil
}

// checkedAdd adds two int64 values and fails closed on overflow.
func checkedAdd(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, metricsOverflowError("checked addition")
	}
	if b < 0 && a < math.MinInt64-b {
		return 0, metricsOverflowError("checked addition")
	}
	return a + b, nil
}

// checkedSub subtracts b from a and fails closed on overflow.
func checkedSub(a, b int64) (int64, error) {
	if b > 0 && a < math.MinInt64+b {
		return 0, metricsOverflowError("checked subtraction")
	}
	if b < 0 && a > math.MaxInt64+b {
		return 0, metricsOverflowError("checked subtraction")
	}
	return a - b, nil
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
