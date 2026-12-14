package internal

import (
	"errors"
	"math/big"
	"testing"

	"bashart/backend/capability/billing/api"
)

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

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
			req:    api.QuoteRequest{Capability: "text", Text: "Hello, world!", TokenMicrocredits: bigOf(12345)},
			want:   (4 + 4096) * 12345, // (13+3)/4 = 4 prompt tokens + default 4096
			tokens: 4096,
		},
		{
			name: "empty prompt only bills the cap",
			req:  api.QuoteRequest{Capability: "text", MaxOutputTokens: 1, TokenMicrocredits: bigOf(1_000_000)},
			// (0+3)/4 = 0 prompt tokens, 1 output token.
			want:   1_000_000,
			tokens: 1,
		},
		{
			name: "large amount stays exact",
			req: api.QuoteRequest{
				Capability:        "text",
				MaxOutputTokens:   131072,
				TokenMicrocredits: bigOf(1_000_000_000_000),
			},
			want:   131072 * 1_000_000_000_000,
			tokens: 131072,
		},
		{
			name: "non integral multiplier truncates once",
			req: api.QuoteRequest{
				Capability:        "text",
				Text:              "x", // (1+3)/4 = 1 prompt token
				MaxOutputTokens:   4096,
				TokenMicrocredits: bigOf(1),
				MultiplierBPS:     3333,
			},
			// (1 + 4096) * 3333 / 10000 = 13,655,301 / 10,000 = 1365
			want:   1365,
			tokens: 4096,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quote, err := QuoteText(tc.req)
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if got := quote.Microcredits.Int64(); got != tc.want {
				t.Fatalf("microcredits = %d, want %d", got, tc.want)
			}
			if quote.OutputTokens != tc.tokens {
				t.Fatalf("output tokens = %d, want %d", quote.OutputTokens, tc.tokens)
			}
			sum := big.NewInt(0)
			for _, line := range quote.Lines {
				sum.Add(sum, &line.Microcredits)
			}
			if sum.Cmp(&quote.Microcredits) != 0 {
				t.Fatalf("breakdown sums to %s, total is %s", sum.String(), quote.Microcredits.String())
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
			req:    api.QuoteRequest{Capability: "video", VideoMillis: 1000, VideoPixels: 1024 * 1024, TokenMicrocredits: bigOf(1)},
			want:   27_034, // ceil(24_576 * 1.1) = 27_034
			tokens: 27_034,
		},
		{
			name:   "five seconds of 720p",
			req:    api.QuoteRequest{Capability: "video", VideoMillis: 5000, VideoPixels: 1280 * 720, TokenMicrocredits: bigOf(1000)},
			want:   118_800_000, // ceil(108_000 * 1.1) = 118_800 tokens * 1000
			tokens: 118_800,
		},
		{
			name:   "unknown duration falls back to the reference",
			req:    api.QuoteRequest{Capability: "video", TokenMicrocredits: bigOf(1)},
			want:   405_504, // ceil(368_640 * 1.1)
			tokens: 405_504,
		},
		{
			name:   "one millisecond still rounds up",
			req:    api.QuoteRequest{Capability: "video", VideoMillis: 1, VideoPixels: 1, TokenMicrocredits: bigOf(7)},
			want:   14, // formula 1 token, headroom ceil(1.1) = 2
			tokens: 2,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quote, err := QuoteVideo(tc.req)
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if got := quote.Microcredits.Int64(); got != tc.want {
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
		{"negative token price", api.QuoteRequest{Capability: "text", TokenMicrocredits: bigOf(-1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := QuoteText(tc.req); !errors.Is(err, api.ErrInvalidRequest) && !errors.Is(err, api.ErrInvalidRequest) {
				// QuoteText rejects the text request; video fields are checked by
				// QuoteVideo.
				if _, videoErr := QuoteVideo(tc.req); !errors.Is(videoErr, api.ErrInvalidRequest) {
					t.Fatalf("neither formula rejected the input: %v / %v", err, videoErr)
				}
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
