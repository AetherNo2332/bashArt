package internal

import (
	"errors"
	"math"
	"math/big"
	"testing"

	"bashart/backend/capability/billing/api"
)

// bigFromDecimal parses an amount that is intentionally larger than int64.
func bigFromDecimal(t *testing.T, raw string) big.Int {
	t.Helper()
	value, ok := new(big.Int).SetString(raw, 10)
	if !ok {
		t.Fatalf("bad decimal %q", raw)
	}
	return *value
}

// sumLineAmounts is the breakdown invariant every quote must keep: the lines,
// including the optional multiplier line, sum to the total.
func sumLineAmounts(quote api.Quote) big.Int {
	sum := new(big.Int)
	for i := range quote.Lines {
		sum.Add(sum, &quote.Lines[i].Microcredits)
	}
	return *sum
}

// TestQuoteImageFixed_ExactMicrocredits pins the fixed image formula: the unit
// price times the image count (default 1, 1..20), multiplied once by the fused
// multiplier with a floor division, matching order.PlanSettle's fixed/per_second
// floor convention. The currency metadata is echoed and never converted.
func TestQuoteImageFixed_ExactMicrocredits(t *testing.T) {
	cases := []struct {
		name         string
		req          api.QuoteRequest
		wantQuantity int64
		wantUnit     int64
		wantBPS      int64
		wantTotal    string
		wantCurrency string
		wantRate     int64
		wantLines    int
	}{
		{
			name:         "default image count is one",
			req:          api.QuoteRequest{Capability: "image", BillingMode: "fixed", UnitPriceMicrocredits: bigOf(250_000)},
			wantQuantity: 1, wantUnit: 250_000, wantBPS: 10_000, wantTotal: "250000", wantLines: 1,
		},
		{
			name:         "explicit one image",
			req:          api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 1, UnitPriceMicrocredits: bigOf(250_000)},
			wantQuantity: 1, wantUnit: 250_000, wantBPS: 10_000, wantTotal: "250000", wantLines: 1,
		},
		{
			name:         "three images",
			req:          api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 3, UnitPriceMicrocredits: bigOf(250_000)},
			wantQuantity: 3, wantUnit: 250_000, wantBPS: 10_000, wantTotal: "750000", wantLines: 1,
		},
		{
			name:         "upper bound twenty images",
			req:          api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 20, UnitPriceMicrocredits: bigOf(100)},
			wantQuantity: 20, wantUnit: 100, wantBPS: 10_000, wantTotal: "2000", wantLines: 1,
		},
		{
			name:         "empty mode defaults image to fixed",
			req:          api.QuoteRequest{Capability: "image", ImageCount: 2, UnitPriceMicrocredits: bigOf(100)},
			wantQuantity: 2, wantUnit: 100, wantBPS: 10_000, wantTotal: "200", wantLines: 1,
		},
		{
			name: "one floor application at 3333 bps",
			// 3 * 12345 = 37035; 37035 * 3333 / 10000 = 12343.7655 -> 12343.
			req:          api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 3, UnitPriceMicrocredits: bigOf(12345), MultiplierBPS: 3333},
			wantQuantity: 3, wantUnit: 12345, wantBPS: 3333, wantTotal: "12343", wantLines: 2,
		},
		{
			name: "fused multiplier floors once",
			// 11000 * 12500 / 10000 = 13750 fused; 2 * 1000 * 13750 / 10000 = 2750.
			req:          api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 2, UnitPriceMicrocredits: bigOf(1000), BaseMultiplierBPS: 11_000, MultiplierBPS: 12_500},
			wantQuantity: 2, wantUnit: 1000, wantBPS: 13_750, wantTotal: "2750", wantLines: 2,
		},
		{
			name: "large unit price stays exact",
			// 20 * 10^18 = 2 * 10^19, beyond int64.
			req:          api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 20, UnitPriceMicrocredits: bigFromDecimal(t, "1000000000000000000")},
			wantQuantity: 20, wantUnit: 1_000_000_000_000_000_000, wantBPS: 10_000, wantTotal: "20000000000000000000", wantLines: 1,
		},
		{
			name:         "zero unit price is a free quote",
			req:          api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 3, UnitPriceMicrocredits: bigOf(0), MultiplierBPS: 3333},
			wantQuantity: 3, wantUnit: 0, wantBPS: 3333, wantTotal: "0", wantLines: 1,
		},
		{
			name:         "currency and rate are echoed without conversion",
			req:          api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 3, UnitPriceMicrocredits: bigOf(250_000), PriceCurrency: "CNY", CurrencyRateMicrocredits: bigOf(140_000)},
			wantQuantity: 3, wantUnit: 250_000, wantBPS: 10_000, wantTotal: "750000", wantCurrency: "CNY", wantRate: 140_000, wantLines: 1,
		},
		{
			name:         "trimmed and lowercased capability and mode",
			req:          api.QuoteRequest{Capability: "  IMAGE ", BillingMode: "  FIXED ", ImageCount: 2, UnitPriceMicrocredits: bigOf(100)},
			wantQuantity: 2, wantUnit: 100, wantBPS: 10_000, wantTotal: "200", wantLines: 1,
		},
		{
			name:         "fixed_request alias canonicalizes to fixed",
			req:          api.QuoteRequest{Capability: "image", BillingMode: "fixed_request", ImageCount: 3, UnitPriceMicrocredits: bigOf(100)},
			wantQuantity: 3, wantUnit: 100, wantBPS: 10_000, wantTotal: "300", wantLines: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quote, err := Quote(tc.req)
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if quote.Capability != "image" {
				t.Fatalf("capability = %q, want canonical image", quote.Capability)
			}
			if quote.BillingMode != "fixed" {
				t.Fatalf("billing mode = %q, want canonical fixed", quote.BillingMode)
			}
			if quote.Quantity != tc.wantQuantity {
				t.Fatalf("quantity = %d, want %d", quote.Quantity, tc.wantQuantity)
			}
			if quote.UnitPriceMicrocredits.Int64() != tc.wantUnit {
				t.Fatalf("unit price = %s, want %d", quote.UnitPriceMicrocredits.String(), tc.wantUnit)
			}
			if quote.MultiplierBPS != tc.wantBPS {
				t.Fatalf("multiplier = %d, want %d", quote.MultiplierBPS, tc.wantBPS)
			}
			if quote.Microcredits.String() != tc.wantTotal {
				t.Fatalf("microcredits = %s, want %s", quote.Microcredits.String(), tc.wantTotal)
			}
			if quote.OutputTokens != 0 {
				t.Fatalf("output tokens = %d, want 0 for a fixed quote", quote.OutputTokens)
			}
			if quote.PriceCurrency != tc.wantCurrency {
				t.Fatalf("currency = %q, want %q", quote.PriceCurrency, tc.wantCurrency)
			}
			if quote.CurrencyRateMicrocredits.Int64() != tc.wantRate {
				t.Fatalf("currency rate = %s, want %d", quote.CurrencyRateMicrocredits.String(), tc.wantRate)
			}
			if len(quote.Lines) != tc.wantLines {
				t.Fatalf("lines = %+v, want %d line(s)", quote.Lines, tc.wantLines)
			}
			first := quote.Lines[0]
			if first.Label != "fixed" || first.Quantity != tc.wantQuantity || first.UnitMicrocredits.Int64() != tc.wantUnit {
				t.Fatalf("fixed line = %+v", first)
			}
			unit := bigOf(tc.wantUnit)
			wantSubtotal := new(big.Int).Mul(big.NewInt(tc.wantQuantity), &unit)
			if first.Microcredits.Cmp(wantSubtotal) != 0 {
				t.Fatalf("fixed line amount = %s, want %s", first.Microcredits.String(), wantSubtotal.String())
			}
			if sum := sumLineAmounts(quote); sum.Cmp(&quote.Microcredits) != 0 {
				t.Fatalf("breakdown sums to %s, total is %s", sum.String(), quote.Microcredits.String())
			}
		})
	}
}

// TestQuoteFixed_CapabilitiesAndAlias proves fixed pricing accepts all four
// capabilities (quantity 1 outside image) and that both fixed spellings are
// reported as canonical "fixed".
func TestQuoteFixed_CapabilitiesAndAlias(t *testing.T) {
	cases := []struct {
		name         string
		req          api.QuoteRequest
		wantCap      string
		wantQuantity int64
		wantUnit     int64
		wantTotal    string
	}{
		{"text fixed", api.QuoteRequest{Capability: "text", BillingMode: "fixed", UnitPriceMicrocredits: bigOf(500)}, "text", 1, 500, "500"},
		{"video fixed", api.QuoteRequest{Capability: "video", BillingMode: "fixed", UnitPriceMicrocredits: bigOf(500)}, "video", 1, 500, "500"},
		{"audio fixed", api.QuoteRequest{Capability: "audio", BillingMode: "fixed", UnitPriceMicrocredits: bigOf(500)}, "audio", 1, 500, "500"},
		{"text fixed_request alias", api.QuoteRequest{Capability: "text", BillingMode: "fixed_request", UnitPriceMicrocredits: bigOf(500)}, "text", 1, 500, "500"},
		{"trimmed fixed_request alias", api.QuoteRequest{Capability: "  Audio ", BillingMode: "  FIXED_REQUEST ", UnitPriceMicrocredits: bigOf(500)}, "audio", 1, 500, "500"},
		{"image without a mode is fixed", api.QuoteRequest{Capability: "image", ImageCount: 2, UnitPriceMicrocredits: bigOf(100)}, "image", 2, 100, "200"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quote, err := Quote(tc.req)
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if quote.Capability != tc.wantCap {
				t.Fatalf("capability = %q, want %q", quote.Capability, tc.wantCap)
			}
			if quote.BillingMode != "fixed" {
				t.Fatalf("billing mode = %q, want canonical fixed", quote.BillingMode)
			}
			if quote.Quantity != tc.wantQuantity {
				t.Fatalf("quantity = %d, want %d", quote.Quantity, tc.wantQuantity)
			}
			if quote.UnitPriceMicrocredits.Int64() != tc.wantUnit {
				t.Fatalf("unit price = %s, want %d", quote.UnitPriceMicrocredits.String(), tc.wantUnit)
			}
			if quote.Microcredits.String() != tc.wantTotal {
				t.Fatalf("microcredits = %s, want %s", quote.Microcredits.String(), tc.wantTotal)
			}
			if quote.OutputTokens != 0 {
				t.Fatalf("quote snapshot = %+v", quote)
			}
			if len(quote.Lines) == 0 || quote.Lines[0].Label != "fixed" {
				t.Fatalf("fixed line missing: %+v", quote.Lines)
			}
			if sum := sumLineAmounts(quote); sum.Cmp(&quote.Microcredits) != 0 {
				t.Fatalf("breakdown sums to %s, total is %s", sum.String(), quote.Microcredits.String())
			}
		})
	}
}

// TestQuotePerSecond_QuantityAndDurationMillis pins the per-second formula:
// Quantity seconds when positive, otherwise ceil(DurationMillis/1000), one
// floor multiplier application (matching order.PlanSettle), and the echoed
// currency metadata. Quantity takes precedence over DurationMillis; image
// count belongs to fixed image pricing and is ignored here.
func TestQuotePerSecond_QuantityAndDurationMillis(t *testing.T) {
	cases := []struct {
		name         string
		req          api.QuoteRequest
		wantCap      string
		wantQuantity int64
		wantUnit     int64
		wantBPS      int64
		wantTotal    string
		wantCurrency string
		wantRate     int64
		wantLines    int
	}{
		{
			name:    "video quantity seconds",
			req:     api.QuoteRequest{Capability: "video", BillingMode: "per_second", Quantity: 7, UnitPriceMicrocredits: bigOf(1000)},
			wantCap: "video", wantQuantity: 7, wantUnit: 1000, wantBPS: 10_000, wantTotal: "7000", wantLines: 1,
		},
		{
			name:    "audio quantity seconds",
			req:     api.QuoteRequest{Capability: "audio", BillingMode: "per_second", Quantity: 4, UnitPriceMicrocredits: bigOf(500)},
			wantCap: "audio", wantQuantity: 4, wantUnit: 500, wantBPS: 10_000, wantTotal: "2000", wantLines: 1,
		},
		{
			name:    "whole second duration",
			req:     api.QuoteRequest{Capability: "video", BillingMode: "per_second", DurationMillis: 1000, UnitPriceMicrocredits: bigOf(1000)},
			wantCap: "video", wantQuantity: 1, wantUnit: 1000, wantBPS: 10_000, wantTotal: "1000", wantLines: 1,
		},
		{
			name:    "partial second rounds up",
			req:     api.QuoteRequest{Capability: "audio", BillingMode: "per_second", DurationMillis: 1001, UnitPriceMicrocredits: bigOf(250)},
			wantCap: "audio", wantQuantity: 2, wantUnit: 250, wantBPS: 10_000, wantTotal: "500", wantLines: 1,
		},
		{
			name:    "two and a half seconds rounds up",
			req:     api.QuoteRequest{Capability: "video", BillingMode: "per_second", DurationMillis: 2500, UnitPriceMicrocredits: bigOf(1000)},
			wantCap: "video", wantQuantity: 3, wantUnit: 1000, wantBPS: 10_000, wantTotal: "3000", wantLines: 1,
		},
		{
			name:    "one millisecond is one second",
			req:     api.QuoteRequest{Capability: "video", BillingMode: "per_second", DurationMillis: 1, UnitPriceMicrocredits: bigOf(7)},
			wantCap: "video", wantQuantity: 1, wantUnit: 7, wantBPS: 10_000, wantTotal: "7", wantLines: 1,
		},
		{
			name:    "1999ms is two seconds",
			req:     api.QuoteRequest{Capability: "video", BillingMode: "per_second", DurationMillis: 1999, UnitPriceMicrocredits: bigOf(100)},
			wantCap: "video", wantQuantity: 2, wantUnit: 100, wantBPS: 10_000, wantTotal: "200", wantLines: 1,
		},
		{
			name:    "quantity wins over duration",
			req:     api.QuoteRequest{Capability: "video", BillingMode: "per_second", Quantity: 5, DurationMillis: 9000, UnitPriceMicrocredits: bigOf(100)},
			wantCap: "video", wantQuantity: 5, wantUnit: 100, wantBPS: 10_000, wantTotal: "500", wantLines: 1,
		},
		{
			name: "one floor application at 3333 bps",
			// 3 * 3333 = 9999; 9999 * 3333 / 10000 = 3332.6667 -> 3332.
			req:     api.QuoteRequest{Capability: "video", BillingMode: "per_second", Quantity: 3, UnitPriceMicrocredits: bigOf(3333), MultiplierBPS: 3333},
			wantCap: "video", wantQuantity: 3, wantUnit: 3333, wantBPS: 3333, wantTotal: "3332", wantLines: 2,
		},
		{
			name: "fused multiplier floors once",
			// 11000 * 12500 / 10000 = 13750 fused; 2 * 1000 * 13750 / 10000 = 2750.
			req:     api.QuoteRequest{Capability: "audio", BillingMode: "per_second", Quantity: 2, UnitPriceMicrocredits: bigOf(1000), BaseMultiplierBPS: 11_000, MultiplierBPS: 12_500},
			wantCap: "audio", wantQuantity: 2, wantUnit: 1000, wantBPS: 13_750, wantTotal: "2750", wantLines: 2,
		},
		{
			name: "max int64 millis rounds up without overflow",
			// ceil(9223372036854775807 / 1000) = 9223372036854776 seconds.
			req:     api.QuoteRequest{Capability: "video", BillingMode: "per_second", DurationMillis: math.MaxInt64, UnitPriceMicrocredits: bigOf(1000)},
			wantCap: "video", wantQuantity: 9_223_372_036_854_776, wantUnit: 1000, wantBPS: 10_000, wantTotal: "9223372036854776000", wantLines: 1,
		},
		{
			name:    "currency and rate are echoed without conversion",
			req:     api.QuoteRequest{Capability: "video", BillingMode: "per_second", Quantity: 3, UnitPriceMicrocredits: bigOf(250_000), PriceCurrency: "CNY", CurrencyRateMicrocredits: bigOf(140_000)},
			wantCap: "video", wantQuantity: 3, wantUnit: 250_000, wantBPS: 10_000, wantTotal: "750000", wantCurrency: "CNY", wantRate: 140_000, wantLines: 1,
		},
		{
			name:    "zero unit price is a free quote",
			req:     api.QuoteRequest{Capability: "audio", BillingMode: "per_second", Quantity: 2, UnitPriceMicrocredits: bigOf(0), MultiplierBPS: 3333},
			wantCap: "audio", wantQuantity: 2, wantUnit: 0, wantBPS: 3333, wantTotal: "0", wantLines: 1,
		},
		{
			name:    "trimmed and lowercased capability and mode",
			req:     api.QuoteRequest{Capability: "  AUDIO ", BillingMode: "  PER_SECOND ", Quantity: 2, UnitPriceMicrocredits: bigOf(100)},
			wantCap: "audio", wantQuantity: 2, wantUnit: 100, wantBPS: 10_000, wantTotal: "200", wantLines: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quote, err := Quote(tc.req)
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if quote.Capability != tc.wantCap {
				t.Fatalf("capability = %q, want %q", quote.Capability, tc.wantCap)
			}
			if quote.BillingMode != "per_second" {
				t.Fatalf("billing mode = %q, want per_second", quote.BillingMode)
			}
			if quote.Quantity != tc.wantQuantity {
				t.Fatalf("quantity = %d, want %d", quote.Quantity, tc.wantQuantity)
			}
			if quote.UnitPriceMicrocredits.Int64() != tc.wantUnit {
				t.Fatalf("unit price = %s, want %d", quote.UnitPriceMicrocredits.String(), tc.wantUnit)
			}
			if quote.MultiplierBPS != tc.wantBPS {
				t.Fatalf("multiplier = %d, want %d", quote.MultiplierBPS, tc.wantBPS)
			}
			if quote.Microcredits.String() != tc.wantTotal {
				t.Fatalf("microcredits = %s, want %s", quote.Microcredits.String(), tc.wantTotal)
			}
			if quote.OutputTokens != 0 {
				t.Fatalf("output tokens = %d, want 0 for a per_second quote", quote.OutputTokens)
			}
			if quote.PriceCurrency != tc.wantCurrency {
				t.Fatalf("currency = %q, want %q", quote.PriceCurrency, tc.wantCurrency)
			}
			if quote.CurrencyRateMicrocredits.Int64() != tc.wantRate {
				t.Fatalf("currency rate = %s, want %d", quote.CurrencyRateMicrocredits.String(), tc.wantRate)
			}
			if len(quote.Lines) != tc.wantLines {
				t.Fatalf("lines = %+v, want %d line(s)", quote.Lines, tc.wantLines)
			}
			first := quote.Lines[0]
			if first.Label != "per_second" || first.Quantity != tc.wantQuantity || first.UnitMicrocredits.Int64() != tc.wantUnit {
				t.Fatalf("per_second line = %+v", first)
			}
			unit := bigOf(tc.wantUnit)
			wantSubtotal := new(big.Int).Mul(big.NewInt(tc.wantQuantity), &unit)
			if first.Microcredits.Cmp(wantSubtotal) != 0 {
				t.Fatalf("per_second line amount = %s, want %s", first.Microcredits.String(), wantSubtotal.String())
			}
			if sum := sumLineAmounts(quote); sum.Cmp(&quote.Microcredits) != 0 {
				t.Fatalf("breakdown sums to %s, total is %s", sum.String(), quote.Microcredits.String())
			}
		})
	}
}

// TestQuote_RejectsInvalidModeInputs covers every documented refusal: unknown
// capabilities and modes, capability/mode mismatches, image count outside
// 1..20, a missing or negative per_second quantity, and negative money.
func TestQuote_RejectsInvalidModeInputs(t *testing.T) {
	cases := []struct {
		name string
		req  api.QuoteRequest
	}{
		{"unknown capability", api.QuoteRequest{Capability: "embedding"}},
		{"empty capability", api.QuoteRequest{}},
		{"audio without a billing mode", api.QuoteRequest{Capability: "audio"}},
		{"token mode does not price image", api.QuoteRequest{Capability: "image", BillingMode: "token", UnitPriceMicrocredits: bigOf(1)}},
		{"token mode does not price audio", api.QuoteRequest{Capability: "audio", BillingMode: "token", TokenMicrocredits: bigOf(1)}},
		{"per_second mode does not price text", api.QuoteRequest{Capability: "text", BillingMode: "per_second", Quantity: 1, UnitPriceMicrocredits: bigOf(1)}},
		{"per_second mode does not price image", api.QuoteRequest{Capability: "image", BillingMode: "per_second", Quantity: 1, UnitPriceMicrocredits: bigOf(1)}},
		{"image count above the ceiling", api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 21, UnitPriceMicrocredits: bigOf(1)}},
		{"image count above the ceiling with the default mode", api.QuoteRequest{Capability: "image", ImageCount: 21, UnitPriceMicrocredits: bigOf(1)}},
		{"negative image count", api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: -1, UnitPriceMicrocredits: bigOf(1)}},
		{"per_second missing quantity and duration", api.QuoteRequest{Capability: "video", BillingMode: "per_second", UnitPriceMicrocredits: bigOf(1)}},
		{"per_second zero quantity and duration", api.QuoteRequest{Capability: "video", BillingMode: "per_second", Quantity: 0, DurationMillis: 0, UnitPriceMicrocredits: bigOf(1)}},
		{"per_second negative quantity", api.QuoteRequest{Capability: "video", BillingMode: "per_second", Quantity: -1, DurationMillis: 1000, UnitPriceMicrocredits: bigOf(1)}},
		{"per_second negative duration", api.QuoteRequest{Capability: "audio", BillingMode: "per_second", DurationMillis: -1, UnitPriceMicrocredits: bigOf(1)}},
		{"per_second negative quantity despite a duration", api.QuoteRequest{Capability: "video", BillingMode: "per_second", Quantity: -1, DurationMillis: 1000, UnitPriceMicrocredits: bigOf(1)}},
		{"per_second negative duration despite a quantity", api.QuoteRequest{Capability: "video", BillingMode: "per_second", Quantity: 2, DurationMillis: -1, UnitPriceMicrocredits: bigOf(1)}},
		{"unknown billing mode", api.QuoteRequest{Capability: "text", BillingMode: "fixed-request"}},
		{"per_minute billing mode", api.QuoteRequest{Capability: "video", BillingMode: "per_minute", Quantity: 1}},
		{"negative fixed unit price", api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 1, UnitPriceMicrocredits: bigOf(-1)}},
		{"negative per_second unit price", api.QuoteRequest{Capability: "video", BillingMode: "per_second", Quantity: 1, UnitPriceMicrocredits: bigOf(-1)}},
		{"negative currency rate in fixed mode", api.QuoteRequest{Capability: "audio", BillingMode: "fixed", UnitPriceMicrocredits: bigOf(1), CurrencyRateMicrocredits: bigOf(-1)}},
		{"negative currency rate in per_second mode", api.QuoteRequest{Capability: "audio", BillingMode: "per_second", Quantity: 1, UnitPriceMicrocredits: bigOf(1), CurrencyRateMicrocredits: bigOf(-1)}},
		{"negative currency rate in token mode", api.QuoteRequest{Capability: "text", TokenMicrocredits: bigOf(1), CurrencyRateMicrocredits: bigOf(-1)}},
		{"negative token price in fixed mode", api.QuoteRequest{Capability: "text", BillingMode: "fixed", UnitPriceMicrocredits: bigOf(1), InputTokenPriceMicrocredits: bigOf(-1)}},
		{"negative unit price in token mode", api.QuoteRequest{Capability: "text", TokenMicrocredits: bigOf(1), UnitPriceMicrocredits: bigOf(-1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Quote(tc.req); !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("err = %v, want ErrInvalidRequest", err)
			}
		})
	}
}

// TestQuote_IgnoresInputsOfOtherModes pins the documented mode-scoping rule:
// the selected formula reads only its own quantity inputs, just as the text and
// video token formulas already ignore each other's fields.
func TestQuote_IgnoresInputsOfOtherModes(t *testing.T) {
	t.Run("fixed image uses ImageCount only", func(t *testing.T) {
		quote, err := Quote(api.QuoteRequest{
			Capability: "image", BillingMode: "fixed", ImageCount: 3,
			Quantity: 9, DurationMillis: 10_000, UnitPriceMicrocredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("quote: %v", err)
		}
		if quote.Quantity != 3 || quote.Microcredits.Int64() != 300 {
			t.Fatalf("quantity = %d, microcredits = %s; want ImageCount only (3, 300)", quote.Quantity, quote.Microcredits.String())
		}
	})
	t.Run("fixed non-image is always one request", func(t *testing.T) {
		quote, err := Quote(api.QuoteRequest{
			Capability: "text", BillingMode: "fixed", ImageCount: 3,
			Quantity: 4, DurationMillis: 5000, UnitPriceMicrocredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("quote: %v", err)
		}
		if quote.Quantity != 1 || quote.Microcredits.Int64() != 100 {
			t.Fatalf("quantity = %d, microcredits = %s; want a single fixed request (1, 100)", quote.Quantity, quote.Microcredits.String())
		}
	})
	t.Run("per_second ignores image count and prefers Quantity", func(t *testing.T) {
		quote, err := Quote(api.QuoteRequest{
			Capability: "video", BillingMode: "per_second", ImageCount: 3,
			Quantity: 2, DurationMillis: 5000, UnitPriceMicrocredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("quote: %v", err)
		}
		if quote.Quantity != 2 || quote.Microcredits.Int64() != 200 {
			t.Fatalf("quantity = %d, microcredits = %s; want Quantity seconds only (2, 200)", quote.Quantity, quote.Microcredits.String())
		}
	})
	t.Run("per_second ignores image count with a duration", func(t *testing.T) {
		quote, err := Quote(api.QuoteRequest{
			Capability: "audio", BillingMode: "per_second", ImageCount: 3,
			DurationMillis: 1500, UnitPriceMicrocredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("quote: %v", err)
		}
		if quote.Quantity != 2 || quote.Microcredits.Int64() != 200 {
			t.Fatalf("quantity = %d, microcredits = %s; want ceil(1500ms)=2 seconds (2, 200)", quote.Quantity, quote.Microcredits.String())
		}
	})
	t.Run("token text ignores fixed and per_second inputs", func(t *testing.T) {
		base, err := Quote(api.QuoteRequest{Capability: "text", Text: "x", MaxOutputTokens: 3, TokenMicrocredits: bigOf(7)})
		if err != nil {
			t.Fatalf("baseline quote: %v", err)
		}
		extra, err := Quote(api.QuoteRequest{
			Capability: "text", Text: "x", MaxOutputTokens: 3, TokenMicrocredits: bigOf(7),
			ImageCount: 3, Quantity: 9, DurationMillis: 5000, UnitPriceMicrocredits: bigOf(999),
		})
		if err != nil {
			t.Fatalf("quote with unrelated inputs: %v", err)
		}
		if base.Microcredits.Cmp(&extra.Microcredits) != 0 || base.Quantity != extra.Quantity ||
			base.OutputTokens != extra.OutputTokens || base.BillingMode != extra.BillingMode ||
			base.UnitPriceMicrocredits.Sign() != 0 || extra.UnitPriceMicrocredits.Sign() != 0 {
			t.Fatalf("token text changed by unrelated inputs: base=%+v extra=%+v", base, extra)
		}
		if len(base.Lines) != len(extra.Lines) {
			t.Fatalf("token lines changed by unrelated inputs: %+v vs %+v", base.Lines, extra.Lines)
		}
	})
	t.Run("token video ignores fixed and per_second inputs", func(t *testing.T) {
		base, err := Quote(api.QuoteRequest{Capability: "video", VideoMillis: 1, VideoPixels: 1, TokenMicrocredits: bigOf(7)})
		if err != nil {
			t.Fatalf("baseline quote: %v", err)
		}
		extra, err := Quote(api.QuoteRequest{
			Capability: "video", VideoMillis: 1, VideoPixels: 1, TokenMicrocredits: bigOf(7),
			ImageCount: 3, Quantity: 9, DurationMillis: 5000, UnitPriceMicrocredits: bigOf(999),
		})
		if err != nil {
			t.Fatalf("quote with unrelated inputs: %v", err)
		}
		if base.Microcredits.Cmp(&extra.Microcredits) != 0 || base.Quantity != extra.Quantity || base.OutputTokens != extra.OutputTokens {
			t.Fatalf("token video changed by unrelated inputs: base=%+v extra=%+v", base, extra)
		}
	})
}

// TestQuote_TokenSnapshotKeepsOutputTokensAndAddsQuantity pins the token-mode
// snapshot: OutputTokens keeps its existing meaning while Quantity carries the
// total quoted token count and currency metadata is echoed.
func TestQuote_TokenSnapshotKeepsOutputTokensAndAddsQuantity(t *testing.T) {
	text, err := Quote(api.QuoteRequest{
		Capability: "text", Text: "Hello, world!", TokenMicrocredits: bigOf(12345),
		PriceCurrency: "USD", CurrencyRateMicrocredits: bigOf(700_000),
	})
	if err != nil {
		t.Fatalf("text quote: %v", err)
	}
	if text.BillingMode != "token" || text.OutputTokens != 4096 || text.Quantity != 4+4096 {
		t.Fatalf("text snapshot = mode %q output %d quantity %d", text.BillingMode, text.OutputTokens, text.Quantity)
	}
	if text.UnitPriceMicrocredits.Sign() != 0 {
		t.Fatalf("token unit price = %s, want 0", text.UnitPriceMicrocredits.String())
	}
	if text.PriceCurrency != "USD" || text.CurrencyRateMicrocredits.Int64() != 700_000 {
		t.Fatalf("text currency snapshot = %q / %s", text.PriceCurrency, text.CurrencyRateMicrocredits.String())
	}
	video, err := Quote(api.QuoteRequest{Capability: "video", TokenMicrocredits: bigOf(1)})
	if err != nil {
		t.Fatalf("video quote: %v", err)
	}
	if video.BillingMode != "token" || video.OutputTokens != 405_504 || video.Quantity != 405_504 {
		t.Fatalf("video snapshot = mode %q output %d quantity %d", video.BillingMode, video.OutputTokens, video.Quantity)
	}
}

// TestQuote_SnapshotMoneyDoesNotAliasTheRequest keeps the quote snapshot an
// auditable value: mutating the request's big.Int amounts after Quote returns
// must not rewrite the quote or its lines.
func TestQuote_SnapshotMoneyDoesNotAliasTheRequest(t *testing.T) {
	req := api.QuoteRequest{
		Capability: "video", BillingMode: "per_second", Quantity: 3,
		UnitPriceMicrocredits: bigOf(12345), CurrencyRateMicrocredits: bigOf(140_000),
		PriceCurrency: "CNY",
	}
	quote, err := Quote(req)
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	req.UnitPriceMicrocredits.SetInt64(1)
	req.CurrencyRateMicrocredits.SetInt64(1)
	if quote.UnitPriceMicrocredits.Int64() != 12345 {
		t.Fatalf("quote unit price aliased the request: %s", quote.UnitPriceMicrocredits.String())
	}
	if quote.CurrencyRateMicrocredits.Int64() != 140_000 {
		t.Fatalf("quote currency rate aliased the request: %s", quote.CurrencyRateMicrocredits.String())
	}
	if quote.Lines[0].UnitMicrocredits.Int64() != 12345 {
		t.Fatalf("quote line unit price aliased the request: %s", quote.Lines[0].UnitMicrocredits.String())
	}
}

// TestQuote_MatchesSettlementConventions pins the same rounding conventions
// order.PlanSettle uses, so a quote reserved as-is settles to the quoted amount
// when actual usage equals the quoted quantity:
//   - per_second: ceil(ActualDurationMillis/1000) * UnitPrice * MultiplierBPS / 10000, floored once;
//   - fixed: Actual = Reserved (the quote total is the hold);
//   - token: one floor multiplier over the summed token lines.
func TestQuote_MatchesSettlementConventions(t *testing.T) {
	// per_second: ceil(2501ms/1000) = 3 seconds; 3 * 999 * 9500 / 10000 =
	// 2847.15 -> 2847, the same value PlanSettle's applyMultiplier yields.
	perSecond, err := Quote(api.QuoteRequest{
		Capability: "video", BillingMode: "per_second", DurationMillis: 2501,
		UnitPriceMicrocredits: bigOf(999), MultiplierBPS: 9500,
	})
	if err != nil {
		t.Fatalf("per_second quote: %v", err)
	}
	if perSecond.Quantity != 3 || perSecond.Microcredits.Int64() != 2847 {
		t.Fatalf("per_second quote = quantity %d amount %s, want 3 seconds / 2847", perSecond.Quantity, perSecond.Microcredits.String())
	}

	// fixed: 3 images * 999 * 9500 / 10000 = 2847.15 -> 2847; PlanSettle charges
	// Actual = Reserved, so reserving the quote total settles to the same 2847.
	fixed, err := Quote(api.QuoteRequest{
		Capability: "image", BillingMode: "fixed", ImageCount: 3,
		UnitPriceMicrocredits: bigOf(999), MultiplierBPS: 9500,
	})
	if err != nil {
		t.Fatalf("fixed quote: %v", err)
	}
	if fixed.Quantity != 3 || fixed.Microcredits.Int64() != 2847 {
		t.Fatalf("fixed quote = quantity %d amount %s, want 3 images / 2847", fixed.Quantity, fixed.Microcredits.String())
	}

	// token: the existing 3333 bps case stays pinned at 1365.
	text, err := Quote(api.QuoteRequest{
		Capability: "text", Text: "x", MaxOutputTokens: 4096, TokenMicrocredits: bigOf(1), MultiplierBPS: 3333,
	})
	if err != nil {
		t.Fatalf("token quote: %v", err)
	}
	if text.Microcredits.Int64() != 1365 {
		t.Fatalf("token quote = %s, want 1365 (existing 3333 bps expectation)", text.Microcredits.String())
	}
}
