package internal

import (
	"errors"
	"math"
	"testing"

	"bashart/backend/capability/billing/api"
)

// TestQuoteText_ExactMicrocredits pins the arithmetic against hand-computed
// values: every amount is an exact integer, never a float.
func TestQuoteText_ExactMicrocredits(t *testing.T) {
	cases := []struct {
		name   string
		req    api.QuoteRequest
		want   int64
		tokens int64
	}{
		{
			name:   "four runes per token rounds up",
			req:    api.QuoteRequest{Capability: "text", Text: "Hello, world!", TokenMicrocredits: 12345},
			want:   (4 + 4096) * 12345, // (13+3)/4 = 4 prompt tokens + default 4096
			tokens: 4096,
		},
		{
			name: "empty prompt only bills the cap",
			req:  api.QuoteRequest{Capability: "text", MaxOutputTokens: 1, TokenMicrocredits: 1_000_000},
			// (0+3)/4 = 0 prompt tokens, 1 output token.
			want:   1_000_000,
			tokens: 1,
		},
		{
			name: "large amount stays exact",
			req: api.QuoteRequest{
				Capability:        "text",
				MaxOutputTokens:   131072,
				TokenMicrocredits: 7_000_000_000,
			},
			want:   131072 * 7_000_000_000,
			tokens: 131072,
		},
		{
			name: "non integral multiplier truncates once",
			req: api.QuoteRequest{
				Capability:        "text",
				Text:              "x", // (1+3)/4 = 1 prompt token
				MaxOutputTokens:   4096,
				TokenMicrocredits: 1,
				MultiplierBPS:     3333,
			},
			// (1 + 4096) * 3333 / 10000 = 13,655,301 / 10,000 = 1365
			want:   1365,
			tokens: 4096,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quote, err := Quote(tc.req)
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if got := quote.Microcredits; got != tc.want {
				t.Fatalf("microcredits = %d, want %d", got, tc.want)
			}
			if quote.OutputTokens != tc.tokens {
				t.Fatalf("output tokens = %d, want %d", quote.OutputTokens, tc.tokens)
			}
			var sum int64
			for _, line := range quote.Lines {
				sum += line.Microcredits
			}
			if sum != quote.Microcredits {
				t.Fatalf("breakdown sums to %d, total is %d", sum, quote.Microcredits)
			}
		})
	}
}

// TestQuoteVideo_ExactMicrocredits pins the Seedance formula and its 10%
// headroom.
func TestQuoteVideo_ExactMicrocredits(t *testing.T) {
	cases := []struct {
		name   string
		req    api.QuoteRequest
		want   int64
		tokens int64
	}{
		{
			name:   "one second of the reference frame",
			req:    api.QuoteRequest{Capability: "video", VideoMillis: 1000, VideoPixels: 1024 * 1024, TokenMicrocredits: 1},
			want:   27_034, // ceil(24_576 * 1.1) = 27_034
			tokens: 27_034,
		},
		{
			name:   "five seconds of 720p",
			req:    api.QuoteRequest{Capability: "video", VideoMillis: 5000, VideoPixels: 1280 * 720, TokenMicrocredits: 1000},
			want:   118_800_000, // ceil(108_000 * 1.1) = 118_800 tokens * 1000
			tokens: 118_800,
		},
		{
			name:   "unknown duration falls back to the reference",
			req:    api.QuoteRequest{Capability: "video", TokenMicrocredits: 1},
			want:   405_504, // ceil(368_640 * 1.1)
			tokens: 405_504,
		},
		{
			name:   "one millisecond still rounds up",
			req:    api.QuoteRequest{Capability: "video", VideoMillis: 1, VideoPixels: 1, TokenMicrocredits: 7},
			want:   14, // formula 1 token, headroom ceil(1.1) = 2
			tokens: 2,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quote, err := Quote(tc.req)
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if got := quote.Microcredits; got != tc.want {
				t.Fatalf("microcredits = %d, want %d", got, tc.want)
			}
			if quote.OutputTokens != tc.tokens {
				t.Fatalf("tokens = %d, want %d", quote.OutputTokens, tc.tokens)
			}
		})
	}
}

// TestCombineMultiplier_RespectsTheCeiling is the 1<<40 boundary case.
func TestCombineMultiplier_RespectsTheCeiling(t *testing.T) {
	cases := []struct {
		name        string
		base, extra int64
		want        int64
		wantErr     bool
	}{
		{"unset becomes 1.0x", 0, 0, 10_000, false},
		{"fusion is exact", 11_000, 12_500, 13_750, false},
		{"ceiling is inclusive", 1 << 40, 10_000, 1 << 40, false},
		{"above the ceiling is refused", 1 << 40, 10_001, 0, true},
		{"overflow is refused", 1 << 40, 1 << 40, 0, true},
		{"negative is refused", -1, 10_000, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CombineMultiplier(tc.base, tc.extra)
			if tc.wantErr {
				if !errors.Is(err, api.ErrInvalidRequest) {
					t.Fatalf("err = %v, want ErrInvalidRequest", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tc.want {
				t.Fatalf("multiplier = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestQuote_RejectsOutOfRangeInputs covers the documented ceilings.
func TestQuote_RejectsOutOfRangeInputs(t *testing.T) {
	cases := []struct {
		name string
		req  api.QuoteRequest
	}{
		{"output above the ceiling", api.QuoteRequest{Capability: "text", MaxOutputTokens: 131073}},
		{"negative output", api.QuoteRequest{Capability: "text", MaxOutputTokens: -1}},
		{"negative video duration", api.QuoteRequest{Capability: "video", VideoMillis: -1}},
		{"negative video pixels", api.QuoteRequest{Capability: "video", VideoPixels: -1}},
		{"negative token price", api.QuoteRequest{Capability: "text", TokenMicrocredits: -1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Quote(tc.req); !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("err = %v, want ErrInvalidRequest", err)
			}
		})
	}
}

// TestTextTokens is the rune estimate table.
func TestTextTokens(t *testing.T) {
	cases := []struct {
		text string
		want int64
	}{
		{"", 0},
		{"a", 1},
		{"abcd", 1},
		{"abcde", 2},
		{"你好世界", 1},
		{"你好世界!?", 2},
	}
	for _, tc := range cases {
		if got := TextTokens(tc.text); got != tc.want {
			t.Errorf("TextTokens(%q) = %d, want %d", tc.text, got, tc.want)
		}
	}
}

// TestQuoteText_UsesTierPrices pins the four-tier text quote: prompt tokens
// use the input price, completion tokens the output price. Cached and
// cache-write tiers are quote inputs for settlement, not quote lines.
func TestQuoteText_UsesTierPrices(t *testing.T) {
	quote, err := Quote(api.QuoteRequest{
		Capability:                       "text",
		Text:                             "Hello, world!", // (13+3)/4 = 4 prompt tokens
		MaxOutputTokens:                  4096,
		InputTokenPriceMicrocredits:      10,
		OutputTokenPriceMicrocredits:     20,
		CachedTokenPriceMicrocredits:     1,
		CacheWriteTokenPriceMicrocredits: 2,
	})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	// 4 prompt tokens * 10 + 4096 output tokens * 20 = 81960.
	if got, want := quote.Microcredits, int64(4*10+4096*20); got != want {
		t.Fatalf("microcredits = %d, want %d", got, want)
	}
	if len(quote.Lines) != 2 {
		t.Fatalf("lines = %+v, want prompt and output only", quote.Lines)
	}
	if quote.Lines[0].Label != "prompt_tokens" || quote.Lines[0].UnitMicrocredits != 10 {
		t.Fatalf("prompt line = %+v", quote.Lines[0])
	}
	if quote.Lines[1].Label != "output_tokens" || quote.Lines[1].UnitMicrocredits != 20 {
		t.Fatalf("output line = %+v", quote.Lines[1])
	}
}

// TestQuoteVideo_UsesOutputTierPrice proves the video formula bills its tokens
// at the output tier when any tier price is set.
func TestQuoteVideo_UsesOutputTierPrice(t *testing.T) {
	quote, err := Quote(api.QuoteRequest{
		Capability:                       "video",
		VideoMillis:                      1000,
		VideoPixels:                      1024 * 1024,
		InputTokenPriceMicrocredits:      100,
		OutputTokenPriceMicrocredits:     3,
		CachedTokenPriceMicrocredits:     50,
		CacheWriteTokenPriceMicrocredits: 60,
	})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	// ceil(24_576 * 1.1) = 27_034 output tokens * 3 = 81_102.
	if got, want := quote.Microcredits, int64(27_034*3); got != want {
		t.Fatalf("microcredits = %d, want %d", got, want)
	}
	if len(quote.Lines) != 2 {
		t.Fatalf("lines = %+v, want formula and headroom", quote.Lines)
	}
	for _, line := range quote.Lines {
		if line.UnitMicrocredits != 3 {
			t.Fatalf("video line %s used unit %d, want the output tier 3", line.Label, line.UnitMicrocredits)
		}
	}
}

// TestQuoteTiers_FallBackToFlatTokenPrice proves the old flat price stays in
// charge when all four tiers are zero, whichever formula is used.
func TestQuoteTiers_FallBackToFlatTokenPrice(t *testing.T) {
	text, err := Quote(api.QuoteRequest{Capability: "text", Text: "x", MaxOutputTokens: 3, TokenMicrocredits: 7})
	if err != nil {
		t.Fatalf("flat text: %v", err)
	}
	if got, want := text.Microcredits, int64((1+3)*7); got != want {
		t.Fatalf("flat text = %d, want %d", got, want)
	}
	video, err := Quote(api.QuoteRequest{Capability: "video", VideoMillis: 1, VideoPixels: 1, TokenMicrocredits: 7})
	if err != nil {
		t.Fatalf("flat video: %v", err)
	}
	if got, want := video.Microcredits, int64(2*7); got != want {
		t.Fatalf("flat video = %d, want %d", got, want)
	}
}

// TestQuoteTiers_AnyNonZeroTierSelectsTierPricing pins the switch: a single
// non-zero tier opts into tier prices for the whole quote (a zero input tier
// then makes prompt tokens free rather than silently reusing the flat price).
func TestQuoteTiers_AnyNonZeroTierSelectsTierPricing(t *testing.T) {
	quote, err := Quote(api.QuoteRequest{
		Capability:                   "text",
		Text:                         "Hello, world!",
		MaxOutputTokens:              1,
		TokenMicrocredits:            999,
		OutputTokenPriceMicrocredits: 5,
	})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	if got, want := quote.Microcredits, int64(5); got != want {
		t.Fatalf("microcredits = %d, want %d (prompt at the zero input tier)", got, want)
	}
}

// TestQuoteTiers_RejectNegativePrices keeps every price a non-negative int64.
func TestQuoteTiers_RejectNegativePrices(t *testing.T) {
	cases := []api.QuoteRequest{
		{Capability: "text", InputTokenPriceMicrocredits: -1},
		{Capability: "text", OutputTokenPriceMicrocredits: -1},
		{Capability: "text", CachedTokenPriceMicrocredits: -1},
		{Capability: "text", CacheWriteTokenPriceMicrocredits: -1},
	}
	for i, req := range cases {
		if _, err := Quote(req); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("case %d: err = %v, want ErrInvalidRequest", i, err)
		}
	}
}

// TestCheckedArithmetic_FailsClosedOnOverflow pins the fail-closed guards:
// near MaxInt64, products and sums must return a classified error instead of
// wrapping or truncating.
func TestCheckedArithmetic_FailsClosedOnOverflow(t *testing.T) {
	if _, err := CheckedMul(math.MaxInt64, 2); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("mul overflow err = %v, want ErrInvalidRequest", err)
	}
	if _, err := CheckedAdd(math.MaxInt64, 1); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("add overflow err = %v, want ErrInvalidRequest", err)
	}
	if _, err := CheckedSub(math.MinInt64, 1); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("sub overflow err = %v, want ErrInvalidRequest", err)
	}
	got, err := CheckedMul(123, 456)
	if err != nil || got != 123*456 {
		t.Fatalf("mul = %d, %v", got, err)
	}
	if _, err := ApplyMultiplier(math.MaxInt64, 10_000); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("apply multiplier overflow err = %v, want ErrInvalidRequest", err)
	}
	got, err = ApplyMultiplier(100, 0)
	if err != nil || got != 100 {
		t.Fatalf("apply multiplier unset = %d, %v", got, err)
	}
}

// TestCheckNonNegativeMicrocredits_Bounds pins the non-negative boundary: zero,
// positive values and the MaxMicrocredits ceiling pass; negatives and MinInt64
// fail closed with ErrInvalidRequest.
func TestCheckNonNegativeMicrocredits_Bounds(t *testing.T) {
	cases := []struct {
		name    string
		amount  int64
		wantErr bool
	}{
		{"zero is allowed", 0, false},
		{"positive amount is allowed", 1_000_000, false},
		{"ceiling is allowed", api.MaxMicrocredits, false},
		{"negative amount is refused", -1, true},
		{"minimum int64 is refused", math.MinInt64, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckNonNegativeMicrocredits(tc.amount)
			if tc.wantErr && err == nil {
				t.Fatalf("CheckNonNegativeMicrocredits(%d) = nil, want ErrInvalidRequest", tc.amount)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("CheckNonNegativeMicrocredits(%d) = %v, want nil", tc.amount, err)
			}
			if tc.wantErr && !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("CheckNonNegativeMicrocredits(%d) err = %v, want ErrInvalidRequest", tc.amount, err)
			}
		})
	}
}

// TestCheckSignedMicrocredits_Bounds pins the symmetric signed boundary: zero,
// positive and negative values inside the range pass; MinInt64 fails closed
// because it has no symmetric positive counterpart.
func TestCheckSignedMicrocredits_Bounds(t *testing.T) {
	cases := []struct {
		name    string
		amount  int64
		wantErr bool
	}{
		{"zero is allowed", 0, false},
		{"positive grant is allowed", 1_000_000, false},
		{"negative dock is allowed", -1_000_000, false},
		{"positive ceiling is allowed", api.MaxMicrocredits, false},
		{"negative ceiling is allowed", -api.MaxMicrocredits, false},
		{"minimum int64 overflows the symmetric range", math.MinInt64, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckSignedMicrocredits(tc.amount)
			if tc.wantErr && err == nil {
				t.Fatalf("CheckSignedMicrocredits(%d) = nil, want ErrInvalidRequest", tc.amount)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("CheckSignedMicrocredits(%d) = %v, want nil", tc.amount, err)
			}
			if tc.wantErr && !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("CheckSignedMicrocredits(%d) err = %v, want ErrInvalidRequest", tc.amount, err)
			}
		})
	}
}
