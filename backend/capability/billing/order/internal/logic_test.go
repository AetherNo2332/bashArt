package internal

import (
	"errors"
	"math"
	"math/big"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

type transitionCase struct {
	from, to string
	legal    bool
}

// TestCanTransition_IsTheDocumentedMatrix walks every (from, to) pair.
func TestCanTransition_IsTheDocumentedMatrix(t *testing.T) {
	cases := []transitionCase{
		{StatusReserved, StatusRunning, true},
		{StatusReserved, StatusSettled, true},
		{StatusReserved, StatusUncertain, true},
		{StatusReserved, StatusRefunded, true},
		{StatusRunning, StatusSettled, true},
		{StatusRunning, StatusUncertain, true},
		{StatusRunning, StatusRefunded, true},
		{StatusRunning, StatusReserved, false},
		{StatusUncertain, StatusSettled, true},
		{StatusUncertain, StatusRefunded, true},
		{StatusUncertain, StatusRunning, false},
		{StatusSettled, StatusRefunded, false},
		{StatusSettled, StatusRunning, false},
		{StatusSettled, StatusUncertain, false},
		{StatusRefunded, StatusRefunded, false},
		{StatusRefunded, StatusSettled, false},
		{"", StatusReserved, false},
		{StatusReserved, "", false},
	}
	for _, tc := range cases {
		if got := CanTransition(tc.from, tc.to); got != tc.legal {
			t.Errorf("CanTransition(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.legal)
		}
		if err := RequireTransition(tc.from, tc.to); (err == nil) != tc.legal {
			t.Errorf("RequireTransition(%q, %q) = %v", tc.from, tc.to, err)
		}
	}
	if err := RequireTransition(StatusSettled, StatusRunning); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("illegal transition is not classified: %v", err)
	}
}

// TestCanTransition_SettledToRefundedIsRefused pins the D2/D6 change: a settled
// order is terminal, because its difference refund is written inside Settle and
// keeps the status settled. There is no partial refund after settlement.
func TestCanTransition_SettledToRefundedIsRefused(t *testing.T) {
	if CanTransition(StatusSettled, StatusRefunded) {
		t.Fatal("settled -> refunded is still allowed")
	}
	if err := RequireTransition(StatusSettled, StatusRefunded); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("RequireTransition(settled, refunded) = %v, want ErrIllegalTransition", err)
	}
	for _, to := range []string{StatusReserved, StatusRunning, StatusUncertain, StatusSettled, StatusRefunded} {
		if CanTransition(StatusSettled, to) {
			t.Errorf("settled -> %s must not be an ordinary transition", to)
		}
	}
	// refunded -> refunded is not an ordinary path either: whole-refund replay
	// is handled explicitly, and restoration is an admin operation.
	if CanTransition(StatusRefunded, StatusRefunded) || CanTransition(StatusRefunded, StatusSettled) {
		t.Fatal("refunded gained an ordinary outgoing edge")
	}
	// Settle is allowed from every non-terminal in-flight state.
	for _, from := range []string{StatusReserved, StatusRunning, StatusUncertain} {
		if !CanTransition(from, StatusSettled) {
			t.Errorf("%s -> settled was removed", from)
		}
	}
}

// TestCanRestore_IsTheExplicitAdminEdge pins the one explicit outgoing edge of
// refunded: Restore may move only a whole-refunded order to settled. It is not
// an ordinary CanTransition edge, and neither in-flight nor settled states pass
// the restore gate (settled is handled by Restore as an idempotent replay).
func TestCanRestore_IsTheExplicitAdminEdge(t *testing.T) {
	if !CanRestore(StatusRefunded) {
		t.Fatal("refunded must be restorable")
	}
	for _, from := range []string{StatusReserved, StatusRunning, StatusUncertain, StatusSettled, ""} {
		if CanRestore(from) {
			t.Errorf("CanRestore(%q) = true, want false", from)
		}
	}
	if CanTransition(StatusRefunded, StatusSettled) {
		t.Fatal("restore leaked into the ordinary transition matrix")
	}
	if CanTransition(StatusRefunded, StatusRefunded) {
		t.Fatal("refunded -> refunded leaked into the ordinary transition matrix")
	}
}

// TestCheckSettle_EnforcesBothCeilings is the over-charge invariant.
func TestCheckSettle_EnforcesBothCeilings(t *testing.T) {
	order := api.Order{ID: "o1"}
	order.ReservedMicrocredits = bigOf(300)
	order.ChargeLimitMicrocredits = bigOf(200)
	cases := []struct {
		name     string
		limitSet bool
		actual   int64
		wantErr  bool
	}{
		{"inside the hold", false, 300, false},
		{"exactly the hold", false, 300, false},
		{"above the hold", false, 301, true},
		{"above the limit", true, 201, true},
		{"at the limit", true, 200, false},
		{"negative", false, -1, true},
	}
	for _, tc := range cases {
		row := order
		row.ChargeLimitSet = tc.limitSet
		err := CheckSettle(row, bigOf(tc.actual))
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr %v", tc.name, err, tc.wantErr)
		}
		if err != nil && !errors.Is(err, api.ErrInsufficientCredits) && !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("%s: unclassified error %v", tc.name, err)
		}
	}
}

// TestCheckRefund_EnforcesTheRemainder is the whole-refund invariant: the
// amount must equal R-A-F. A smaller amount is a partial refund
// (ErrInvalidRequest), a larger one exceeds the remainder (ErrRefundExceeds).
func TestCheckRefund_EnforcesTheRemainder(t *testing.T) {
	order := api.Order{ID: "o1"}
	order.ReservedMicrocredits = bigOf(300)
	order.ActualMicrocredits = bigOf(200)
	order.RefundedMicrocredits = bigOf(50)
	cases := []struct {
		amount  int64
		wantErr error
	}{
		{1, api.ErrInvalidRequest},
		{49, api.ErrInvalidRequest},
		{50, nil},
		{51, api.ErrRefundExceeds},
	}
	for _, tc := range cases {
		err := CheckRefund(order, bigOf(tc.amount))
		if (err != nil) != (tc.wantErr != nil) {
			t.Errorf("refund %d: err = %v", tc.amount, err)
		}
		if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
			t.Errorf("refund %d: err = %v, want %v", tc.amount, err, tc.wantErr)
		}
	}
	// A negative remainder (a supplement-settled order can have A > R) is
	// clamped to zero instead of turning into a credit.
	over := api.Order{ID: "o2"}
	over.ReservedMicrocredits = bigOf(100)
	over.ActualMicrocredits = bigOf(120)
	if err := CheckRefund(over, bigOf(1)); !errors.Is(err, api.ErrRefundExceeds) {
		t.Fatalf("negative remainder refund err = %v, want ErrRefundExceeds", err)
	}
	if err := CheckRefund(over, bigOf(0)); err != nil {
		t.Fatalf("zero against a clamped remainder err = %v, want nil", err)
	}
}

// TestThresholds_FallBackToTheContractDefaults keeps the clocks injectable but
// safe when unset.
func TestThresholds_FallBackToTheContractDefaults(t *testing.T) {
	want := api.Thresholds{ReviewStaleAfter: 15 * time.Minute, AutoRefundCutoff: 40 * time.Minute}
	if got := Thresholds(nil, "text"); got != want {
		t.Fatalf("nil resolver = %+v", got)
	}
	if got := Thresholds(func(string) api.Thresholds { return api.Thresholds{} }, "text"); got != want {
		t.Fatalf("zero override = %+v", got)
	}
	custom := func(string) api.Thresholds {
		return api.Thresholds{ReviewStaleAfter: time.Minute, AutoRefundCutoff: 2 * time.Minute}
	}
	if got := Thresholds(custom, "video"); got != custom("video") {
		t.Fatalf("override ignored: %+v", got)
	}
}

// TestStale_IsInclusiveAtTheBoundary pins the 15m boundary.
func TestStale_IsInclusiveAtTheBoundary(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	thresholds := Thresholds(nil, "text")
	cases := []struct {
		age  time.Duration
		want bool
	}{
		{14*time.Minute + 59*time.Second, false},
		{15 * time.Minute, true},
		{40 * time.Minute, true},
	}
	for _, tc := range cases {
		order := api.Order{UpdatedAt: now.Add(-tc.age)}
		if got := Stale(order, now, thresholds); got != tc.want {
			t.Errorf("age %s: stale = %v", tc.age, got)
		}
	}
	if Stale(api.Order{}, now, thresholds) {
		t.Error("an order without a timestamp is stale")
	}
}

// TestDeltas_KeepTheLedgerBalanced proves every movement nets into the
// documented entry type. A settle row now depends on the hold: reserved drops
// by min(A, R) and available drops by the supplement max(A-R, 0).
func TestDeltas_KeepTheLedgerBalanced(t *testing.T) {
	cases := []struct {
		name                string
		available, reserved int64
	}{
		{"reserve", -100, 100},
		{"settle", 0, -100},
		{"settle_above_hold", -20, -100},
		{"refund", 100, -100},
	}
	for _, tc := range cases {
		var available, reserved big.Int
		switch tc.name {
		case "reserve":
			available, reserved = ReserveDeltas(bigOf(100))
		case "settle":
			plan := movementFor(bigOf(100), bigOf(100))
			available, reserved = plan.AvailableDelta, plan.ReservedDelta
		case "settle_above_hold":
			plan := movementFor(bigOf(100), bigOf(120))
			available, reserved = plan.AvailableDelta, plan.ReservedDelta
		case "refund":
			available, reserved = RefundDeltas(bigOf(100))
		}
		if available.Int64() != tc.available || reserved.Int64() != tc.reserved {
			t.Errorf("%s deltas = %s/%s, want %d/%d", tc.name,
				available.String(), reserved.String(), tc.available, tc.reserved)
		}
	}

	// The refund/supplement split is the other half of the same movement.
	below := movementFor(bigOf(100), bigOf(60))
	if below.Refund.Int64() != 40 || below.Supplement.Sign() != 0 {
		t.Errorf("below hold: refund=%s supplement=%s, want 40/0", below.Refund.String(), below.Supplement.String())
	}
	above := movementFor(bigOf(100), bigOf(120))
	if above.Refund.Sign() != 0 || above.Supplement.Int64() != 20 {
		t.Errorf("above hold: refund=%s supplement=%s, want 0/20", above.Refund.String(), above.Supplement.String())
	}
}

// textOrder is one token order with all four tiers and a 1.2x multiplier.
func textOrder() api.Order {
	order := api.Order{
		ID:                               "o-text",
		Capability:                       "text",
		BillingMode:                      BillingModeToken,
		UsageAvailable:                   true,
		MultiplierBPS:                    12000,
		ChargeLimitSet:                   false,
		InputTokenPriceMicrocredits:      bigOf(10),
		OutputTokenPriceMicrocredits:     bigOf(30),
		CachedTokenPriceMicrocredits:     bigOf(3),
		CacheWriteTokenPriceMicrocredits: bigOf(7),
	}
	order.ReservedMicrocredits = bigOf(50_000)
	return order
}

// TestSettleUsage_ComputeTextTiers pins the four-tier token formula:
//
//	output*OutputPrice + max(input-cached-cacheWrite, 0)*InputPrice
//	  + cached*CachedPrice + cacheWrite*CacheWritePrice
//
// multiplied by multiplierBPS/10000 with the floor applied once.
func TestSettleUsage_ComputeTextTiers(t *testing.T) {
	order := textOrder()
	cases := []struct {
		name string
		req  api.SettleRequest
		want int64
	}{
		{
			name: "all four tiers",
			// output 50*30=1500; billable input 1000-200-100=700*10=7000;
			// cached 200*3=600; cache-write 100*7=700; total 9800 * 12000/10000 = 11760.
			req:  api.SettleRequest{InputTokens: 1000, CachedTokens: 200, CacheWriteTokens: 100, OutputTokens: 50},
			want: 11760,
		},
		{
			name: "cached plus cache-write may exceed input",
			// billable input is clamped to 0: output 10*30=300; cached 80*3=240;
			// cache-write 50*7=350; total 890 * 1.2 = 1068.
			req:  api.SettleRequest{InputTokens: 100, CachedTokens: 80, CacheWriteTokens: 50, OutputTokens: 10},
			want: 1068,
		},
		{
			name: "no usage is free",
			req:  api.SettleRequest{},
			want: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := PlanSettle(order, tc.req)
			if err != nil {
				t.Fatalf("plan: %v", err)
			}
			if got := plan.Actual.Int64(); got != tc.want {
				t.Fatalf("actual = %d, want %d", got, tc.want)
			}
			wantRefund := order.ReservedMicrocredits.Int64() - tc.want
			if got := plan.Refund.Int64(); got != wantRefund {
				t.Fatalf("refund = %d, want %d", got, wantRefund)
			}
			if plan.Supplement.Sign() != 0 {
				t.Fatalf("supplement = %s, want 0", plan.Supplement.String())
			}
			if got := plan.ReservedDelta.Int64(); got != -tc.want {
				t.Fatalf("reserved delta = %d, want %d", got, -tc.want)
			}
			if plan.AvailableDelta.Sign() != 0 {
				t.Fatalf("available delta = %s, want 0", plan.AvailableDelta.String())
			}
		})
	}
}

// TestSettleUsage_TextTierMultiplierFloorsOnce pins the big.Int floor:
// 5 input tokens * 1 microcredit = 5; 3333 bps => 16665/10000 = 1.
func TestSettleUsage_TextTierMultiplierFloorsOnce(t *testing.T) {
	order := api.Order{
		ID: "o-floor", Capability: "text", BillingMode: BillingModeToken,
		UsageAvailable: true, MultiplierBPS: 3333,
	}
	order.ReservedMicrocredits = bigOf(1000)
	order.InputTokenPriceMicrocredits = bigOf(1)
	plan, err := PlanSettle(order, api.SettleRequest{InputTokens: 5})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Actual.Int64() != 1 {
		t.Fatalf("actual = %d, want 1 (floor once)", plan.Actual.Int64())
	}
}

// TestSettleUsage_TokenChargeLimitCapsAndRefunds pins the token-only truncation:
// ChargeLimitSet && actual > limit sets actual=limit, and the difference to the
// hold becomes the refund.
func TestSettleUsage_TokenChargeLimitCapsAndRefunds(t *testing.T) {
	order := textOrder()
	order.ChargeLimitSet = true
	order.ChargeLimitMicrocredits = bigOf(1000)
	plan, err := PlanSettle(order, api.SettleRequest{InputTokens: 1000, OutputTokens: 50})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Actual.Int64() != 1000 {
		t.Fatalf("actual = %d, want the charge limit 1000", plan.Actual.Int64())
	}
	if plan.Refund.Int64() != 49_000 || plan.Supplement.Sign() != 0 {
		t.Fatalf("refund/supplement = %s/%s, want 49000/0", plan.Refund.String(), plan.Supplement.String())
	}
}

// TestSettleUsage_VideoUsesOutputOnly proves video token settlement ignores
// input, cached and cache-write tokens entirely.
func TestSettleUsage_VideoUsesOutputOnly(t *testing.T) {
	order := api.Order{
		ID: "o-video", Capability: "video", BillingMode: BillingModeToken,
		UsageAvailable: true, MultiplierBPS: 20000,
		InputTokenPriceMicrocredits:      bigOf(100),
		OutputTokenPriceMicrocredits:     bigOf(5),
		CachedTokenPriceMicrocredits:     bigOf(50),
		CacheWriteTokenPriceMicrocredits: bigOf(60),
	}
	order.ReservedMicrocredits = bigOf(12_000)
	plan, err := PlanSettle(order, api.SettleRequest{
		InputTokens: 9999, CachedTokens: 500, CacheWriteTokens: 500, OutputTokens: 1000,
	})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	// 1000 output tokens * 5 = 5000, * 2.0 = 10000; input tiers are ignored.
	if plan.Actual.Int64() != 10_000 {
		t.Fatalf("actual = %d, want 10000 (output only)", plan.Actual.Int64())
	}
	if plan.Refund.Int64() != 2000 || plan.Supplement.Sign() != 0 {
		t.Fatalf("refund/supplement = %s/%s, want 2000/0", plan.Refund.String(), plan.Supplement.String())
	}
}

// TestSettleUsage_LegacyUsageUnavailableFailsClosed is the pure half of the
// legacy-usage guard: usage_available=false may not be treated as zero usage.
func TestSettleUsage_LegacyUsageUnavailableFailsClosed(t *testing.T) {
	order := textOrder()
	order.UsageAvailable = false
	if _, err := PlanSettle(order, api.SettleRequest{OutputTokens: 10}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
}

// TestSettleUsage_PerSecondAndFixed covers the two non-token modes:
// ceil(duration/1000)*unitPrice*bps/10000 for per_second (over the limit
// requires review), and actual=reserved for fixed.
func TestSettleUsage_PerSecondAndFixed(t *testing.T) {
	perSecond := api.Order{
		ID: "o-audio", Capability: "audio", BillingMode: BillingModePerSecond,
		UsageAvailable: true, MultiplierBPS: 12000,
		ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(120),
	}
	perSecond.ReservedMicrocredits = bigOf(200)
	perSecond.UnitPriceMicrocredits = bigOf(10)

	// 9001 ms => ceil(9.001) = 10 seconds; 10*10*1.2 = 120 (at the limit).
	plan, err := PlanSettle(perSecond, api.SettleRequest{ActualDurationMillis: 9001})
	if err != nil {
		t.Fatalf("per_second plan: %v", err)
	}
	if plan.Actual.Int64() != 120 {
		t.Fatalf("per_second actual = %d, want 120", plan.Actual.Int64())
	}
	// One more second crosses the limit and must be reviewed, not truncated.
	if _, err := PlanSettle(perSecond, api.SettleRequest{ActualDurationMillis: 10_001}); err == nil || !errors.Is(err, api.ErrInsufficientCredits) || !strings.Contains(err.Error(), "requires review") {
		t.Fatalf("per_second over limit err = %v, want ErrInsufficientCredits containing requires review", err)
	}

	fixed := api.Order{
		ID: "o-fixed", Capability: "text", BillingMode: BillingModeFixed,
		UsageAvailable: true, MultiplierBPS: 10000,
		ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(80),
	}
	fixed.ReservedMicrocredits = bigOf(100)
	if _, err := PlanSettle(fixed, api.SettleRequest{OutputTokens: 9999}); err == nil || !strings.Contains(err.Error(), "requires review") {
		t.Fatalf("fixed over limit err = %v, want a requires-review refusal", err)
	}
	fixed.ChargeLimitSet = false
	plan, err = PlanSettle(fixed, api.SettleRequest{})
	if err != nil {
		t.Fatalf("fixed plan: %v", err)
	}
	if plan.Actual.Int64() != 100 || plan.Refund.Sign() != 0 || plan.Supplement.Sign() != 0 {
		t.Fatalf("fixed plan = actual %d refund %s supplement %s, want 100/0/0",
			plan.Actual.Int64(), plan.Refund.String(), plan.Supplement.String())
	}
}

// TestSettleUsage_RejectsNegativeAndUnknownInputs keeps malformed usage out of
// the money math, and keeps an unknown billing mode closed.
func TestSettleUsage_RejectsNegativeAndUnknownInputs(t *testing.T) {
	order := textOrder()
	badReqs := []api.SettleRequest{
		{InputTokens: -1},
		{OutputTokens: -1},
		{CachedTokens: -1},
		{CacheWriteTokens: -1},
		{ActualDurationMillis: -1},
		{Quantity: -1},
	}
	for i, req := range badReqs {
		if _, err := PlanSettle(order, req); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("negative case %d: err = %v, want ErrInvalidRequest", i, err)
		}
	}
	unknown := order
	unknown.BillingMode = "subscription"
	if _, err := PlanSettle(unknown, api.SettleRequest{}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("unknown billing mode err = %v, want ErrInvalidRequest", err)
	}
}

// TestNormalizeBillingModeAndMultiplier pins the reserve defaults: empty mode
// is token, a zero multiplier is 1.0x, and the mode spelling rules and the
// multiplier ceiling are the pricing facade's shared ones.
func TestNormalizeBillingModeAndMultiplier(t *testing.T) {
	modes := []struct {
		in   string
		want string
	}{
		{"", BillingModeToken},
		{"token", BillingModeToken},
		{" TOKEN ", BillingModeToken},
		{"per_second", BillingModePerSecond},
		{" Per_Second ", BillingModePerSecond},
		{"fixed", BillingModeFixed},
		{" FIXED ", BillingModeFixed},
		// The legacy quote alias canonicalizes to fixed before storage, so a
		// quote's canonical mode and the stored order agree.
		{"fixed_request", BillingModeFixed},
		{"  FIXED_REQUEST ", BillingModeFixed},
	}
	for _, tc := range modes {
		got, err := NormalizeBillingMode(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("NormalizeBillingMode(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	if _, err := NormalizeBillingMode("bogus"); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("bogus billing mode err = %v, want ErrInvalidRequest", err)
	}

	multipliers := []struct {
		in      int64
		want    int64
		wantErr bool
	}{
		{0, 10_000, false},
		{1, 1, false},
		{12_000, 12_000, false},
		{1 << 40, 1 << 40, false},
		{1<<40 + 1, 0, true},
		{math.MaxInt64, 0, true},
		{-1, 0, true},
	}
	for _, tc := range multipliers {
		got, err := NormalizeMultiplier(tc.in)
		if tc.wantErr {
			if !errors.Is(err, api.ErrInvalidRequest) {
				t.Errorf("NormalizeMultiplier(%d) err = %v, want ErrInvalidRequest", tc.in, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("NormalizeMultiplier(%d) = %d, %v; want %d", tc.in, got, err, tc.want)
		}
	}

	// A stored snapshot above the shared ceiling is refused before a settle
	// formula can multiply money by it.
	over := api.Order{BillingMode: BillingModeFixed, MultiplierBPS: 1<<40 + 1}
	if err := ValidateSnapshot(over); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("ValidateSnapshot(above ceiling) = %v, want ErrInvalidRequest", err)
	}
	atCeiling := api.Order{BillingMode: BillingModeFixed, MultiplierBPS: 1 << 40}
	if err := ValidateSnapshot(atCeiling); err != nil {
		t.Fatalf("ValidateSnapshot(at ceiling) = %v, want nil", err)
	}
}

// TestSettleRefundReference_IsDistinctFromWholeRefund pins the new ledger key.
func TestSettleRefundReference_IsDistinctFromWholeRefund(t *testing.T) {
	if got := SettleRefundReference("o1"); got != "order:o1:settle-refund" {
		t.Fatalf("SettleRefundReference = %q", got)
	}
	if Reference("o1", EntryOrderRefund) == SettleRefundReference("o1") {
		t.Fatal("the difference refund collides with the whole-order refund reference")
	}
	if got := RefundReference("o1", "k1"); got != "order:o1:refund:k1" {
		t.Fatalf("RefundReference = %q, want order:o1:refund:k1", got)
	}
	if got := RestoreReference("o1"); got != "order:o1:restore" {
		t.Fatalf("RestoreReference = %q, want order:o1:restore", got)
	}
	keys := map[string]bool{}
	for _, key := range []string{
		Reference("o1", EntryOrderReserve), Reference("o1", EntryOrderSettle),
		SettleRefundReference("o1"), RefundReference("o1", "k1"), RefundReference("o1", "k2"),
		RestoreReference("o1"),
	} {
		if keys[key] {
			t.Fatalf("ledger reference %q is not unique", key)
		}
		keys[key] = true
	}
}

// TestPlanRestore_ReusesTheSettleFormulaAndRefusesMissingInputs pins the
// restore computation: it is exactly the settlement formula (token tiers,
// video output-only, per_second duration, fixed hold) and charge-limit rule,
// but refuses to guess when the formula has no trusted input.
func TestPlanRestore_ReusesTheSettleFormulaAndRefusesMissingInputs(t *testing.T) {
	token := api.Order{
		ID: "o-token", Capability: "text", BillingMode: BillingModeToken,
		UsageAvailable: true, MultiplierBPS: 10000,
		ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(200),
	}
	token.ReservedMicrocredits = bigOf(500)
	token.OutputTokenPriceMicrocredits = bigOf(1)
	// 300 output tokens = 300, truncated to the 200 charge limit; Refund=300.
	plan, err := PlanRestore(token, api.SettleRequest{OutputTokens: 300})
	if err != nil {
		t.Fatalf("token restore plan: %v", err)
	}
	if plan.Actual.Int64() != 200 || plan.Refund.Int64() != 300 {
		t.Fatalf("token restore plan = actual %d refund %d, want 200/300", plan.Actual.Int64(), plan.Refund.Int64())
	}
	// An untrusted usage snapshot is not guessed as zero.
	legacy := token
	legacy.UsageAvailable = false
	if _, err := PlanRestore(legacy, api.SettleRequest{OutputTokens: 300}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("legacy token restore err = %v, want ErrInvalidRequest", err)
	}

	// video bills output tokens only: input/cached/cache-write are ignored.
	video := api.Order{
		ID: "o-video", Capability: "video", BillingMode: BillingModeToken,
		UsageAvailable: true, MultiplierBPS: 10000,
	}
	video.ReservedMicrocredits = bigOf(500)
	video.OutputTokenPriceMicrocredits = bigOf(1)
	video.InputTokenPriceMicrocredits = bigOf(100)
	plan, err = PlanRestore(video, api.SettleRequest{InputTokens: 999, CachedTokens: 999, CacheWriteTokens: 999, OutputTokens: 30})
	if err != nil {
		t.Fatalf("video restore plan: %v", err)
	}
	if plan.Actual.Int64() != 30 || plan.Refund.Int64() != 470 {
		t.Fatalf("video restore plan = actual %d refund %d, want 30/470", plan.Actual.Int64(), plan.Refund.Int64())
	}

	// per_second needs a positive duration: a missing one is refused instead of
	// treating the hold as the charge.
	perSecond := api.Order{
		ID: "o-audio", Capability: "audio", BillingMode: BillingModePerSecond,
		UsageAvailable: true, MultiplierBPS: 10000,
	}
	perSecond.ReservedMicrocredits = bigOf(500)
	perSecond.UnitPriceMicrocredits = bigOf(10)
	if _, err := PlanRestore(perSecond, api.SettleRequest{}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("per_second restore without duration err = %v, want ErrInvalidRequest", err)
	}
	plan, err = PlanRestore(perSecond, api.SettleRequest{ActualDurationMillis: 2500})
	if err != nil {
		t.Fatalf("per_second restore plan: %v", err)
	}
	if plan.Actual.Int64() != 30 || plan.Refund.Int64() != 470 {
		t.Fatalf("per_second restore plan = actual %d refund %d, want 30/470", plan.Actual.Int64(), plan.Refund.Int64())
	}
	// per_second still refuses a charge above its limit for review.
	perSecond.ChargeLimitSet = true
	perSecond.ChargeLimitMicrocredits = bigOf(20)
	if _, err := PlanRestore(perSecond, api.SettleRequest{ActualDurationMillis: 2500}); !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("per_second restore over limit err = %v, want ErrInsufficientCredits", err)
	}

	// fixed charges the hold, so Refunded becomes zero after restore.
	fixed := api.Order{
		ID: "o-fixed", Capability: "text", BillingMode: BillingModeFixed,
		UsageAvailable: true, MultiplierBPS: 10000,
	}
	fixed.ReservedMicrocredits = bigOf(400)
	plan, err = PlanRestore(fixed, api.SettleRequest{})
	if err != nil {
		t.Fatalf("fixed restore plan: %v", err)
	}
	if plan.Actual.Int64() != 400 || plan.Refund.Sign() != 0 {
		t.Fatalf("fixed restore plan = actual %d refund %s, want 400/0", plan.Actual.Int64(), plan.Refund.String())
	}

	// Unknown mode and negative inputs stay closed.
	unknown := token
	unknown.BillingMode = "subscription"
	if _, err := PlanRestore(unknown, api.SettleRequest{OutputTokens: 10}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("unknown mode restore err = %v, want ErrInvalidRequest", err)
	}
	if _, err := PlanRestore(token, api.SettleRequest{OutputTokens: -1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative usage restore err = %v, want ErrInvalidRequest", err)
	}
}

// TestSettleUsage_DeclaredOperatorOverride pins PlanDeclaredSettle: the explicit
// AdminResolve override charges the declared amount, ignores the billing-mode
// formula and usage_available, still enforces the hold and charge-limit
// ceilings (no supplement above the hold), and refunds the difference.
func TestSettleUsage_DeclaredOperatorOverride(t *testing.T) {
	order := api.Order{
		ID: "o-declared", Capability: "text", BillingMode: BillingModeFixed,
		UsageAvailable: false, MultiplierBPS: 10000,
	}
	order.ReservedMicrocredits = bigOf(500)
	// A fixed order would charge all 500 via PlanSettle; the declared override
	// charges 200 and refunds 300 even though usage is unavailable.
	plan, err := PlanDeclaredSettle(order, bigOf(200))
	if err != nil {
		t.Fatalf("declared plan: %v", err)
	}
	if plan.Actual.Int64() != 200 || plan.Refund.Int64() != 300 || plan.Supplement.Sign() != 0 {
		t.Fatalf("declared plan = actual %d refund %d supplement %s, want 200/300/0",
			plan.Actual.Int64(), plan.Refund.Int64(), plan.Supplement.String())
	}
	if plan.ReservedDelta.Int64() != -200 || plan.AvailableDelta.Sign() != 0 {
		t.Fatalf("declared deltas = %s/%s, want -200/0", plan.ReservedDelta.String(), plan.AvailableDelta.String())
	}

	// Above the hold is refused: the declared path never supplements.
	if _, err := PlanDeclaredSettle(order, bigOf(501)); !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("declared above the hold err = %v, want ErrInsufficientCredits", err)
	}
	// Above the charge limit is refused too.
	order.ChargeLimitSet = true
	order.ChargeLimitMicrocredits = bigOf(150)
	if _, err := PlanDeclaredSettle(order, bigOf(151)); !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("declared above the limit err = %v, want ErrInsufficientCredits", err)
	}
	// At the limit is accepted and still refunds the difference to the hold.
	plan, err = PlanDeclaredSettle(order, bigOf(150))
	if err != nil {
		t.Fatalf("declared at the limit: %v", err)
	}
	if plan.Actual.Int64() != 150 || plan.Refund.Int64() != 350 {
		t.Fatalf("declared at the limit = actual %d refund %d, want 150/350", plan.Actual.Int64(), plan.Refund.Int64())
	}
	// A negative declared amount is a caller mistake.
	if _, err := PlanDeclaredSettle(order, bigOf(-1)); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative declared amount err = %v, want ErrInvalidRequest", err)
	}
}

// TestSettleUsage_PerSecondLargeDurationDoesNotOverflow pins the ceil without
// adding 999: a duration near MaxInt64 must reach the charge-limit "requires
// review" ceiling, not wrap into a negative actual.
func TestSettleUsage_PerSecondLargeDurationDoesNotOverflow(t *testing.T) {
	order := api.Order{
		ID: "o-huge", Capability: "audio", BillingMode: BillingModePerSecond,
		UsageAvailable: true, MultiplierBPS: 10000, ChargeLimitSet: true,
	}
	order.ChargeLimitMicrocredits = bigOf(100)
	order.ReservedMicrocredits = bigOf(200)
	order.UnitPriceMicrocredits = bigOf(1)
	_, err := PlanSettle(order, api.SettleRequest{ActualDurationMillis: math.MaxInt64})
	if !errors.Is(err, api.ErrInsufficientCredits) || !strings.Contains(err.Error(), "requires review") {
		t.Fatalf("huge duration err = %v, want ErrInsufficientCredits containing requires review", err)
	}
}

// TestSettleUsage_NegativeSnapshotRejected keeps a negative price snapshot out
// of the money math (Reserve rejects it even earlier).
func TestSettleUsage_NegativeSnapshotRejected(t *testing.T) {
	order := textOrder()
	order.OutputTokenPriceMicrocredits = bigOf(-1)
	if _, err := PlanSettle(order, api.SettleRequest{OutputTokens: 10}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative snapshot err = %v, want ErrInvalidRequest", err)
	}
}

// A token tier that measured usage consumed must carry a frozen price. A zero
// tier price is a missing price and must fail closed instead of silently
// billing that usage at zero.
func TestSettleUsage_MissingTierPriceFailsClosed(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*api.Order)
		req    api.SettleRequest
	}{
		{"input", func(o *api.Order) { o.InputTokenPriceMicrocredits = bigOf(0) }, api.SettleRequest{InputTokens: 10}},
		{"output", func(o *api.Order) { o.OutputTokenPriceMicrocredits = bigOf(0) }, api.SettleRequest{OutputTokens: 10}},
		{"cached", func(o *api.Order) { o.CachedTokenPriceMicrocredits = bigOf(0) }, api.SettleRequest{InputTokens: 20, CachedTokens: 10}},
		{"cache_write", func(o *api.Order) { o.CacheWriteTokenPriceMicrocredits = bigOf(0) }, api.SettleRequest{InputTokens: 20, CacheWriteTokens: 10}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			order := textOrder()
			tc.mutate(&order)
			if _, err := PlanSettle(order, tc.req); !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("missing %s price err = %v, want ErrInvalidRequest", tc.name, err)
			}
		})
	}
	// Video token billing is output-only by contract: its input tiers are not
	// read, so a zero input-tier price is not a missing price there.
	video := api.Order{
		ID: "o-video", Capability: "video", BillingMode: BillingModeToken,
		UsageAvailable: true, MultiplierBPS: 10000,
	}
	video.ReservedMicrocredits = bigOf(1000)
	video.OutputTokenPriceMicrocredits = bigOf(5)
	plan, err := PlanSettle(video, api.SettleRequest{InputTokens: 100, CachedTokens: 5, CacheWriteTokens: 5, OutputTokens: 10})
	if err != nil || plan.Actual.Int64() != 50 {
		t.Fatalf("video output-only plan = %+v err=%v", plan, err)
	}
}

// A per_second order settled with no measured duration would bill zero seconds
// and silently release the whole hold. Missing duration is not a zero second
// usage.
func TestSettleUsage_PerSecondRequiresPositiveDuration(t *testing.T) {
	order := api.Order{
		ID: "o-audio", Capability: "audio", BillingMode: BillingModePerSecond,
		UsageAvailable: true, MultiplierBPS: 10000,
	}
	order.ReservedMicrocredits = bigOf(1000)
	order.UnitPriceMicrocredits = bigOf(10)
	if _, err := PlanSettle(order, api.SettleRequest{}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("zero duration err = %v, want ErrInvalidRequest", err)
	}
	if _, err := PlanSettle(order, api.SettleRequest{ActualDurationMillis: -1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative duration err = %v, want ErrInvalidRequest", err)
	}
	plan, err := PlanSettle(order, api.SettleRequest{ActualDurationMillis: 1})
	if err != nil || plan.Actual.Int64() != 10 {
		t.Fatalf("one millisecond plan = %+v err=%v, want one billed second 10", plan, err)
	}
}

// TestRestoreChargeReference_EmbedsTheRecoveryKey pins the ledger reference of the
// programmatic restore-charge seam: the caller referenceKey is appended when
// present, while the audited HTTP entry leaves it empty and keeps the fixed
// suffix.
func TestRestoreChargeReference_EmbedsTheRecoveryKey(t *testing.T) {
	if got := RestoreChargeReference("o1", ""); got != "order:o1:restore-charge" {
		t.Fatalf("fixed reference = %q", got)
	}
	if got := RestoreChargeReference("o1", "rec-1"); got != "order:o1:restore-charge:rec-1" {
		t.Fatalf("by-reference reference = %q", got)
	}
}
