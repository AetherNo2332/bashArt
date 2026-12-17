package internal

import (
	"errors"
	"math"
	"testing"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/pricing"
)

// newPricing builds the zero-port pricing facade used by the parity tables.
func newPricing(t *testing.T) *pricing.T {
	t.Helper()
	p, err := pricing.New(pricing.Deps{})
	if err != nil {
		t.Fatalf("pricing.New: %v", err)
	}
	return p
}

// TestBillingRules_BillingModeParity locks the single source of the billing
// mode vocabulary: the quote and the stored order canonicalize the same table
// of spellings to the same value, including the legacy fixed_request alias, and
// refuse the same unknown spellings.
func TestBillingRules_BillingModeParity(t *testing.T) {
	p := newPricing(t)
	cases := []struct {
		raw  string
		want string
	}{
		{"token", "token"},
		{" TOKEN ", "token"},
		{"fixed", "fixed"},
		{" FIXED ", "fixed"},
		{"fixed_request", "fixed"},
		{"  Fixed_Request ", "fixed"},
		{"per_second", "per_second"},
		{" Per_Second ", "per_second"},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			orderMode, err := NormalizeBillingMode(tc.raw)
			if err != nil || orderMode != tc.want {
				t.Fatalf("order.NormalizeBillingMode(%q) = %q, %v; want %q", tc.raw, orderMode, err, tc.want)
			}
			quoteMode, ok := pricing.CanonicalBillingMode(tc.raw)
			if !ok || quoteMode != tc.want {
				t.Fatalf("pricing.CanonicalBillingMode(%q) = %q, %v; want %q", tc.raw, quoteMode, ok, tc.want)
			}
			// Video accepts all three formulas, so one quote request proves the
			// quote reports exactly the mode the order will store.
			quote, err := p.Quote(api.QuoteRequest{
				Capability:            "video",
				BillingMode:           tc.raw,
				UnitPriceMicrocredits: bigOf(1),
				VideoMillis:           1000,
				DurationMillis:        1000,
				TokenMicrocredits:     bigOf(1),
			})
			if err != nil {
				t.Fatalf("quote(%q): %v", tc.raw, err)
			}
			if quote.BillingMode != orderMode {
				t.Fatalf("quote mode = %q, order mode = %q; want both %q", quote.BillingMode, orderMode, tc.want)
			}
		})
	}

	// Empty defaults: the stored mode means token and a video quote defaults to
	// token; both report the same canonical value.
	orderMode, err := NormalizeBillingMode("")
	if err != nil || orderMode != pricing.BillingModeToken {
		t.Fatalf("empty order mode = %q, %v; want token", orderMode, err)
	}
	quote, err := p.Quote(api.QuoteRequest{Capability: "video", TokenMicrocredits: bigOf(1)})
	if err != nil || quote.BillingMode != orderMode {
		t.Fatalf("default quote mode = %q, %v; want %q", quote.BillingMode, err, orderMode)
	}

	for _, raw := range []string{"bogus", "fixed-request", "per-second", "token_request"} {
		if _, err := NormalizeBillingMode(raw); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("order.NormalizeBillingMode(%q) err = %v, want ErrInvalidRequest", raw, err)
		}
		if _, ok := pricing.CanonicalBillingMode(raw); ok {
			t.Errorf("pricing.CanonicalBillingMode(%q) accepted an unknown spelling", raw)
		}
		if _, err := p.Quote(api.QuoteRequest{
			Capability: "video", BillingMode: raw, UnitPriceMicrocredits: bigOf(1), DurationMillis: 1000,
		}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("quote(%q) err = %v, want ErrInvalidRequest", raw, err)
		}
	}
}

// TestBillingRules_MultiplierParity locks MaxMultiplierBPS = 1<<40 as the one
// ceiling both the quote fusion and the order reserve/settle snapshot enforce,
// with inclusive boundary and overflow refusal.
func TestBillingRules_MultiplierParity(t *testing.T) {
	p := newPricing(t)
	if pricing.MaxMultiplierBPS != int64(1)<<40 {
		t.Fatalf("MaxMultiplierBPS = %d, want 1<<40", pricing.MaxMultiplierBPS)
	}
	cases := []struct {
		name string
		bps  int64
		want int64
		ok   bool
	}{
		{"zero defaults to 1.0x", 0, 10_000, true},
		{"one bps is kept", 1, 1, true},
		{"1.0x is kept", 10_000, 10_000, true},
		{"ceiling is inclusive", 1 << 40, 1 << 40, true},
		{"above ceiling is refused", 1<<40 + 1, 0, false},
		{"int64 overflow is refused", math.MaxInt64, 0, false},
		{"negative is refused", -1, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orderBPS, orderErr := NormalizeMultiplier(tc.bps)
			// CombineMultiplier(bps, 0) fuses bps with the default 1.0x, so it
			// checks the same single-multiplier ceiling on the quote side.
			quoteBPS, quoteErr := p.CombineMultiplier(tc.bps, 0)
			if tc.ok {
				if orderErr != nil || orderBPS != tc.want {
					t.Fatalf("order.NormalizeMultiplier(%d) = %d, %v; want %d", tc.bps, orderBPS, orderErr, tc.want)
				}
				if quoteErr != nil || quoteBPS != tc.want {
					t.Fatalf("pricing.CombineMultiplier(%d, 0) = %d, %v; want %d", tc.bps, quoteBPS, quoteErr, tc.want)
				}
				return
			}
			if !errors.Is(orderErr, api.ErrInvalidRequest) {
				t.Fatalf("order.NormalizeMultiplier(%d) err = %v, want ErrInvalidRequest", tc.bps, orderErr)
			}
			if !errors.Is(quoteErr, api.ErrInvalidRequest) {
				t.Fatalf("pricing.CombineMultiplier(%d, 0) err = %v, want ErrInvalidRequest", tc.bps, quoteErr)
			}
		})
	}

	// The ceiling also holds through Quote: 1<<40 is a valid quote multiplier,
	// 1<<40+1 is refused before any formula runs.
	if _, err := p.Quote(api.QuoteRequest{
		Capability: "video", BillingMode: "fixed", UnitPriceMicrocredits: bigOf(1), MultiplierBPS: 1 << 40,
	}); err != nil {
		t.Fatalf("quote at the ceiling: %v", err)
	}
	if _, err := p.Quote(api.QuoteRequest{
		Capability: "video", BillingMode: "fixed", UnitPriceMicrocredits: bigOf(1), MultiplierBPS: 1<<40 + 1,
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("quote above the ceiling err = %v, want ErrInvalidRequest", err)
	}
}

// TestBillingRules_CeilSecondsParity locks the one per_second rounding rule:
// Quote's quantity and order.PlanSettle's charge agree on every duration,
// including the MaxInt64 boundary where adding 999 would overflow.
func TestBillingRules_CeilSecondsParity(t *testing.T) {
	p := newPricing(t)
	if got := pricing.CeilSeconds(0); got != 0 {
		t.Fatalf("CeilSeconds(0) = %d, want 0", got)
	}
	if got := pricing.CeilSeconds(-1); got != 0 {
		t.Fatalf("CeilSeconds(-1) = %d, want 0", got)
	}
	cases := []struct {
		name   string
		millis int64
		want   int64
	}{
		{"one millisecond rounds up to one second", 1, 1},
		{"999 ms rounds up to one second", 999, 1},
		{"exact second stays one", 1000, 1},
		{"one millisecond over rounds to two", 1001, 2},
		{"half second rounds up", 1500, 2},
		{"9001 ms rounds to ten", 9001, 10},
		{"exact ten seconds", 10_000, 10},
		{"MaxInt64 does not overflow", math.MaxInt64, 9_223_372_036_854_776},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pricing.CeilSeconds(tc.millis); got != tc.want {
				t.Fatalf("pricing.CeilSeconds(%d) = %d, want %d", tc.millis, got, tc.want)
			}
			// One microcredit per second at 1.0x makes the quoted total and the
			// settled actual both equal the billed seconds.
			quote, err := p.Quote(api.QuoteRequest{
				Capability:            "video",
				BillingMode:           "per_second",
				DurationMillis:        tc.millis,
				UnitPriceMicrocredits: bigOf(1),
			})
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if quote.Quantity != tc.want || quote.Microcredits.Int64() != tc.want {
				t.Fatalf("quote quantity/microcredits = %d/%s, want %d", quote.Quantity, quote.Microcredits.String(), tc.want)
			}

			order := api.Order{
				ID:                    "order-per-second",
				BillingMode:           BillingModePerSecond,
				UnitPriceMicrocredits: bigOf(1),
				MultiplierBPS:         10_000,
			}
			order.ReservedMicrocredits = bigOf(math.MaxInt64)
			plan, err := PlanSettle(order, api.SettleRequest{ActualDurationMillis: tc.millis})
			if err != nil {
				t.Fatalf("PlanSettle: %v", err)
			}
			if plan.Actual.Int64() != tc.want {
				t.Fatalf("PlanSettle actual = %s, want %d", plan.Actual.String(), tc.want)
			}
			if plan.Actual.Sign() <= 0 {
				t.Fatalf("PlanSettle actual wrapped to %s", plan.Actual.String())
			}
		})
	}
}
