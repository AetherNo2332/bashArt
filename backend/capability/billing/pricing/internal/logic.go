// Package internal holds the pure formula of capability/billing/pricing.
// Everything here is table-driveable: no clock, no port, no allocation of
// state. Money is math/big all the way down, including the intermediate values.
package internal

import (
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"bashart/backend/capability/billing/api"
)

const (
	defaultMaxOutputTokens      = int64(4096)
	maxOutputTokens             = int64(131072)
	defaultReferenceVideoMillis = int64(15_000)
	videoHeadroomBPS            = int64(1000)
	maxMultiplierBPS            = int64(1) << 40
	defaultMultiplierBPS        = int64(10_000)
	// referenceVideoPixels is the 1024x1024 reference frame used when a video
	// request does not know its resolution.
	referenceVideoPixels = int64(1024 * 1024)
	// videoFrameRate and videoTokenDivisor are the Seedance formula constants:
	// one second of the 1024x1024 reference at 24 fps is the token unit.
	videoFrameRate         = int64(24)
	videoTokenDivisor      = int64(1_024_000)
	basisPointsDenominator = int64(10_000)
)

// TextTokens is the documented prompt estimate: one token per four runes,
// rounded up. It never calls a tokenizer, so a quote cannot drift with a model
// vocabulary update.
func TextTokens(text string) int64 {
	runes := int64(utf8.RuneCountInString(text))
	return (runes + 3) / 4
}

// ResolveOutputTokens applies the default and the hard ceiling of a text
// completion.
func ResolveOutputTokens(requested int64) (int64, error) {
	switch {
	case requested < 0:
		return 0, fmt.Errorf("%w: max_output_tokens must be >= 0", api.ErrInvalidRequest)
	case requested == 0:
		return defaultMaxOutputTokens, nil
	case requested > maxOutputTokens:
		return 0, fmt.Errorf("%w: max_output_tokens %d is above the %d ceiling", api.ErrInvalidRequest, requested, maxOutputTokens)
	}
	return requested, nil
}

// VideoTokens is the Seedance formula:
//
//	ceil(millis * pixels * 24 / 1_024_000)
//
// and then the 10% headroom, rounded up again. An unknown duration falls back
// to 15000 ms, an unknown resolution to 1024x1024.
func VideoTokens(millis, pixels int64) (*big.Int, *big.Int, error) {
	switch {
	case millis < 0:
		return nil, nil, fmt.Errorf("%w: video_millis must be >= 0", api.ErrInvalidRequest)
	case pixels < 0:
		return nil, nil, fmt.Errorf("%w: video_pixels must be >= 0", api.ErrInvalidRequest)
	}
	duration := millis
	if duration == 0 {
		duration = defaultReferenceVideoMillis
	}
	frame := pixels
	if frame == 0 {
		frame = referenceVideoPixels
	}

	numerator := new(big.Int).Mul(big.NewInt(duration), big.NewInt(frame))
	numerator.Mul(numerator, big.NewInt(videoFrameRate))
	formula := ceilDiv(numerator, big.NewInt(videoTokenDivisor))

	headroom := ceilDiv(
		new(big.Int).Mul(formula, big.NewInt(basisPointsDenominator+videoHeadroomBPS)),
		big.NewInt(basisPointsDenominator),
	)
	return formula, headroom, nil
}

// CombineMultiplier fuses two basis-point multipliers. Zero means "unset" and
// becomes 10000 (1.0x); the fused value must stay within 1<<40.
func CombineMultiplier(baseBPS, extraBPS int64) (int64, error) {
	if baseBPS < 0 || extraBPS < 0 {
		return 0, fmt.Errorf("%w: multipliers must be >= 0", api.ErrInvalidRequest)
	}
	base := baseBPS
	if base == 0 {
		base = defaultMultiplierBPS
	}
	extra := extraBPS
	if extra == 0 {
		extra = defaultMultiplierBPS
	}
	fused := new(big.Int).Mul(big.NewInt(base), big.NewInt(extra))
	fused.Quo(fused, big.NewInt(basisPointsDenominator))
	if !fused.IsInt64() || fused.Int64() > maxMultiplierBPS {
		return 0, fmt.Errorf("%w: combined multiplier %s is above the %d ceiling", api.ErrInvalidRequest, fused.String(), maxMultiplierBPS)
	}
	if fused.Sign() <= 0 {
		return 0, fmt.Errorf("%w: combined multiplier must be positive", api.ErrInvalidRequest)
	}
	return fused.Int64(), nil
}

// QuoteText prices prompt + completion tokens and records both components.
func QuoteText(req api.QuoteRequest) (api.Quote, error) {
	if strings.TrimSpace(req.Capability) != "" && req.Capability != "text" {
		return api.Quote{}, fmt.Errorf("%w: capability %q is not text", api.ErrInvalidRequest, req.Capability)
	}
	if err := validateQuotePrices(req); err != nil {
		return api.Quote{}, err
	}
	output, err := ResolveOutputTokens(req.MaxOutputTokens)
	if err != nil {
		return api.Quote{}, err
	}
	multiplier, err := CombineMultiplier(req.BaseMultiplierBPS, req.MultiplierBPS)
	if err != nil {
		return api.Quote{}, err
	}

	prompt := TextTokens(req.Text)
	inputUnit, outputUnit := req.TokenMicrocredits, req.TokenMicrocredits
	if hasTierPrices(req) {
		// Four-tier pricing: prompt tokens are input tokens, completion tokens
		// are output tokens. Cached/cache-write prices matter at settlement, not
		// in a quote (a quote has no cache usage to price).
		inputUnit = req.InputTokenPriceMicrocredits
		outputUnit = req.OutputTokenPriceMicrocredits
	}
	quote := api.Quote{Capability: "text", OutputTokens: output, MultiplierBPS: multiplier}
	quote.Lines = append(quote.Lines,
		line("prompt_tokens", prompt, inputUnit),
		line("output_tokens", output, outputUnit),
	)
	if err := finish(&quote, multiplier); err != nil {
		return api.Quote{}, err
	}
	return quote, nil
}

// QuoteVideo prices the Seedance formula plus its headroom.
func QuoteVideo(req api.QuoteRequest) (api.Quote, error) {
	if strings.TrimSpace(req.Capability) != "" && req.Capability != "video" {
		return api.Quote{}, fmt.Errorf("%w: capability %q is not video", api.ErrInvalidRequest, req.Capability)
	}
	if err := validateQuotePrices(req); err != nil {
		return api.Quote{}, err
	}
	formula, headroom, err := VideoTokens(req.VideoMillis, req.VideoPixels)
	if err != nil {
		return api.Quote{}, err
	}
	multiplier, err := CombineMultiplier(req.BaseMultiplierBPS, req.MultiplierBPS)
	if err != nil {
		return api.Quote{}, err
	}
	if !headroom.IsInt64() {
		return api.Quote{}, fmt.Errorf("%w: video token count overflows int64", api.ErrInvalidRequest)
	}

	unit := req.TokenMicrocredits
	if hasTierPrices(req) {
		// Video output is billed at the output tier only.
		unit = req.OutputTokenPriceMicrocredits
	}
	extra := new(big.Int).Sub(headroom, formula)
	quote := api.Quote{Capability: "video", OutputTokens: headroom.Int64(), MultiplierBPS: multiplier}
	quote.Lines = append(quote.Lines,
		line("video_formula_tokens", formula.Int64(), unit),
		line("video_headroom_tokens", extra.Int64(), unit),
	)
	if err := finish(&quote, multiplier); err != nil {
		return api.Quote{}, err
	}
	return quote, nil
}

// hasTierPrices switches a quote to the four-tier text prices when any tier is
// non-zero. All four zero keeps the old flat TokenMicrocredits quote.
func hasTierPrices(req api.QuoteRequest) bool {
	return req.InputTokenPriceMicrocredits.Sign() != 0 ||
		req.OutputTokenPriceMicrocredits.Sign() != 0 ||
		req.CachedTokenPriceMicrocredits.Sign() != 0 ||
		req.CacheWriteTokenPriceMicrocredits.Sign() != 0
}

// validateQuotePrices rejects any negative price, whether it is the flat one or
// one of the four tiers.
func validateQuotePrices(req api.QuoteRequest) error {
	for _, price := range []*big.Int{
		&req.TokenMicrocredits,
		&req.InputTokenPriceMicrocredits,
		&req.OutputTokenPriceMicrocredits,
		&req.CachedTokenPriceMicrocredits,
		&req.CacheWriteTokenPriceMicrocredits,
	} {
		if price.Sign() < 0 {
			return fmt.Errorf("%w: token price must be >= 0", api.ErrInvalidRequest)
		}
	}
	return nil
}

// finish sums the component lines, applies the multiplier and appends the
// multiplier row so the breakdown always adds up to the total.
func finish(quote *api.Quote, multiplierBPS int64) error {
	subtotal := new(big.Int)
	for i := range quote.Lines {
		subtotal.Add(subtotal, &quote.Lines[i].Microcredits)
	}
	total := new(big.Int).Mul(subtotal, big.NewInt(multiplierBPS))
	delta := new(big.Int).Quo(total, big.NewInt(basisPointsDenominator))
	total.Sub(delta, subtotal)
	if total.Sign() != 0 {
		quote.Lines = append(quote.Lines, api.QuoteLine{
			Label:            "multiplier",
			Quantity:         multiplierBPS,
			UnitMicrocredits: big.Int{},
			Microcredits:     *total,
		})
	}
	quote.Microcredits = *delta
	return nil
}

func line(label string, quantity int64, unit big.Int) api.QuoteLine {
	amount := new(big.Int).Mul(big.NewInt(quantity), &unit)
	return api.QuoteLine{Label: label, Quantity: quantity, UnitMicrocredits: *new(big.Int).Set(&unit), Microcredits: *amount}
}

func ceilDiv(numerator, denominator *big.Int) *big.Int {
	if denominator.Sign() == 0 {
		return new(big.Int)
	}
	sum := new(big.Int).Add(numerator, new(big.Int).Sub(denominator, big.NewInt(1)))
	return sum.Quo(sum, denominator)
}
