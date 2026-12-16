package pricing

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

// TestNew_HasNoPorts proves the pricing facade is constructible without any
// external capability.
func TestNew_HasNoPorts(t *testing.T) {
	inner, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if inner == nil {
		t.Fatal("nil facade")
	}
}

// TestQuoteText_FacadeMatchesTheInternalFormula keeps the two layers aligned:
// a text request with no billing mode goes through the token formula via the
// single Quote entry.
func TestQuoteText_FacadeMatchesTheInternalFormula(t *testing.T) {
	inner, _ := New(Deps{})
	quote, err := inner.Quote(api.QuoteRequest{
		Capability:        "text",
		Text:              "Hello, world!",
		TokenMicrocredits: bigOf(12345),
	})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	if quote.Microcredits.Int64() != (4+DefaultMaxOutputTokens)*12345 {
		t.Fatalf("quote = %s", quote.Microcredits.String())
	}
	if quote.Capability != "text" || quote.MultiplierBPS != 10000 {
		t.Fatalf("quote header = %+v", quote)
	}
	if quote.BillingMode != "token" || quote.Quantity != 4+DefaultMaxOutputTokens {
		t.Fatalf("quote snapshot = mode %q quantity %d", quote.BillingMode, quote.Quantity)
	}
}

// TestQuoteVideo_FacadeUsesTheReferenceDuration pins the documented default.
func TestQuoteVideo_FacadeUsesTheReferenceDuration(t *testing.T) {
	inner, _ := New(Deps{})
	quote, err := inner.Quote(api.QuoteRequest{Capability: "video", TokenMicrocredits: bigOf(1)})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	// 15000ms * 1024*1024 pixels * 24 / 1024000 = 368640 formula tokens, +10%.
	if quote.OutputTokens != 405504 {
		t.Fatalf("tokens = %d, want 405504", quote.OutputTokens)
	}
	if quote.Microcredits.Int64() != 405504 {
		t.Fatalf("quote = %s", quote.Microcredits.String())
	}
	if quote.BillingMode != "token" || quote.Quantity != 405504 {
		t.Fatalf("quote snapshot = mode %q quantity %d", quote.BillingMode, quote.Quantity)
	}
}

// TestQuote_RejectsTheWrongCapability keeps the formulas and modes separate: a
// known capability paired with a mode that does not price it is refused, and
// so is a capability outside the closed set.
func TestQuote_RejectsTheWrongCapability(t *testing.T) {
	inner, _ := New(Deps{})
	if _, err := inner.Quote(api.QuoteRequest{Capability: "text", BillingMode: "per_second", Quantity: 1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
	if _, err := inner.Quote(api.QuoteRequest{Capability: "image", BillingMode: "token"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
	if _, err := inner.Quote(api.QuoteRequest{Capability: "embedding"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
}

// TestQuote_FacadeDispatchesFixedAndPerSecond proves the single facade entry
// reaches the image fixed and per-second formulas (text/video token coverage is
// above and in the contract test).
func TestQuote_FacadeDispatchesFixedAndPerSecond(t *testing.T) {
	inner, _ := New(Deps{})
	image, err := inner.Quote(api.QuoteRequest{
		Capability:            "image",
		BillingMode:           "fixed_request",
		ImageCount:            3,
		UnitPriceMicrocredits: bigOf(250_000),
		MultiplierBPS:         9000,
	})
	if err != nil {
		t.Fatalf("image fixed: %v", err)
	}
	if image.BillingMode != "fixed" || image.Quantity != 3 || image.Microcredits.Int64() != 675_000 {
		t.Fatalf("image fixed quote = %+v", image)
	}
	video, err := inner.Quote(api.QuoteRequest{
		Capability:            "video",
		BillingMode:           "per_second",
		DurationMillis:        2500,
		UnitPriceMicrocredits: bigOf(1000),
	})
	if err != nil {
		t.Fatalf("video per_second: %v", err)
	}
	if video.BillingMode != "per_second" || video.Quantity != 3 || video.Microcredits.Int64() != 3000 {
		t.Fatalf("video per_second quote = %+v", video)
	}
}

// TestCombineMultiplier_FacadeBoundary is the 1<<40 edge through the facade.
func TestCombineMultiplier_FacadeBoundary(t *testing.T) {
	inner, _ := New(Deps{})
	got, err := inner.CombineMultiplier(MaxMultiplierBPS, 10_000)
	if err != nil || got != MaxMultiplierBPS {
		t.Fatalf("boundary = %d, %v", got, err)
	}
	if _, err := inner.CombineMultiplier(MaxMultiplierBPS, 10_001); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("above the ceiling accepted: %v", err)
	}
}

// TestCreditScale_IsTheFixedPointUnit keeps the money unit explicit.
func TestCreditScale_IsTheFixedPointUnit(t *testing.T) {
	if CreditScale != 1_000_000 {
		t.Fatalf("CreditScale = %d", CreditScale)
	}
	if DefaultReferenceVideoMillis != 15_000 || MaxOutputTokens != 131072 || DefaultMaxOutputTokens != 4096 {
		t.Fatal("pricing constants drifted")
	}
}
