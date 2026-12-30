// Package internal holds the pure formula of capability/billing/pricing.
// Everything here is table-driveable: no clock, no port, no allocation of
// state. Money is int64 microcredits all the way down, and every
// multiplication, addition or subtraction is checked for int64 overflow and
// fails closed with a classified error instead of silently truncating.
package internal

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"bashart/backend/capability/billing/api"
)

const (
	defaultMaxOutputTokens      = int64(4096)
	maxOutputTokens             = int64(131072)
	defaultReferenceVideoMillis = int64(15_000)
	videoHeadroomBPS            = int64(1000)
	// MaxMultiplierBPS bounds the fused multiplier: 1<<40 (about 1.1e12) is
	// already absurd, anything above it is a configuration bug, not a price.
	// The pricing facade and the order state machine share this one ceiling.
	MaxMultiplierBPS = int64(1) << 40
	// DefaultMultiplierBPS is the 1.0x multiplier used when a request leaves
	// the multiplier unset (zero).
	DefaultMultiplierBPS = int64(10_000)
	// referenceVideoPixels is the 1024x1024 reference frame used when a video
	// request does not know its resolution.
	referenceVideoPixels = int64(1024 * 1024)
	// videoFrameRate and videoTokenDivisor are the Seedance formula constants:
	// one second of the 1024x1024 reference at 24 fps is the token unit.
	videoFrameRate    = int64(24)
	videoTokenDivisor = int64(1_024_000)
	BasisPointsDenominator = int64(10_000)
	// millisPerSecond is the unit of per_second billing: both the quote and
	// the settlement round a millisecond duration up to whole seconds with it.
	millisPerSecond = int64(1000)
	// defaultImageCount and maxImageCount bound the billable image quantity of
	// a fixed image quote. Zero means one image; 21 or more is refused, matching
	// the legacy QuoteImage semantics for image generation requests.
	defaultImageCount = int64(1)
	maxImageCount     = 20
	// Billing modes accepted and reported by Quote, matching the canonical
	// values order.NormalizeBillingMode stores. billingModeFixedAlias is only an
	// accepted input alias; it is never reported or persisted.
	BillingModeToken      = "token"
	BillingModeFixed      = "fixed"
	billingModeFixedAlias = "fixed_request"
	BillingModePerSecond  = "per_second"
)

// overflowError wraps api.ErrInvalidRequest with a fail-closed overflow
// classification. A price or count that cannot be represented as int64 is a
// configuration / input bug, never a silent truncation.
func overflowError(operation string) error {
	return fmt.Errorf("%w: %s exceeds int64 microcredit range", api.ErrInvalidRequest, operation)
}

// CheckedMul multiplies two int64 values and fails closed on overflow.
func CheckedMul(a, b int64) (int64, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	if a == math.MinInt64 || b == math.MinInt64 {
		return 0, overflowError("checked multiplication")
	}
	if (a > 0) == (b > 0) {
		if a > 0 {
			if b > math.MaxInt64/a {
				return 0, overflowError("checked multiplication")
			}
		} else {
			if (-a) > math.MaxInt64/(-b) {
				return 0, overflowError("checked multiplication")
			}
		}
	} else if a > 0 {
		if b < math.MinInt64/a {
			return 0, overflowError("checked multiplication")
		}
	} else {
		if a < math.MinInt64/b {
			return 0, overflowError("checked multiplication")
		}
	}
	return a * b, nil
}

// CheckedAdd adds two int64 values and fails closed on overflow.
func CheckedAdd(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, overflowError("checked addition")
	}
	if b < 0 && a < math.MinInt64-b {
		return 0, overflowError("checked addition")
	}
	return a + b, nil
}

// CheckedSub subtracts b from a and fails closed on overflow.
func CheckedSub(a, b int64) (int64, error) {
	if b > 0 && a < math.MinInt64+b {
		return 0, overflowError("checked subtraction")
	}
	if b < 0 && a > math.MaxInt64+b {
		return 0, overflowError("checked subtraction")
	}
	return a - b, nil
}

// CheckNonNegativeMicrocredits rejects a negative microcredit amount (order
// reserve, settlement, refund, top-up) and anything above
// api.MaxMicrocredits. Zero and the ceiling are allowed; a negative or
// out-of-range amount fails closed with a classified error instead of being
// silently truncated or wrapped.
func CheckNonNegativeMicrocredits(amount int64) error {
	switch {
	case amount < 0:
		return fmt.Errorf("%w: microcredit amount must be >= 0", api.ErrInvalidRequest)
	case amount > api.MaxMicrocredits:
		return fmt.Errorf("%w: microcredit amount %d is above the %d ceiling", api.ErrInvalidRequest, amount, api.MaxMicrocredits)
	}
	return nil
}

// CheckSignedMicrocredits validates a signed microcredit amount used by wallet
// grant / dock entries. The allowed range is the symmetric
// [-api.MaxMicrocredits, api.MaxMicrocredits]; math.MinInt64 has no symmetric
// positive counterpart and fails closed instead of wrapping.
func CheckSignedMicrocredits(amount int64) error {
	switch {
	case amount > api.MaxMicrocredits:
		return fmt.Errorf("%w: microcredit amount %d is above the %d ceiling", api.ErrInvalidRequest, amount, api.MaxMicrocredits)
	case amount < -api.MaxMicrocredits:
		return fmt.Errorf("%w: microcredit amount %d is below the -%d floor", api.ErrInvalidRequest, amount, api.MaxMicrocredits)
	}
	return nil
}

// ApplyMultiplier applies a basis-point multiplier to an amount: amount*bps /
// 10000, floor division. bps == 0 means unset and becomes 10000 (1.0x). The
// multiplication is checked for overflow before the floor division.
func ApplyMultiplier(amount, bps int64) (int64, error) {
	if bps == 0 {
		bps = DefaultMultiplierBPS
	}
	product, err := CheckedMul(amount, bps)
	if err != nil {
		return 0, err
	}
	return product / BasisPointsDenominator, nil
}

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
// to 15000 ms, an unknown resolution to 1024x1024. Every intermediate
// multiplication is checked for overflow.
func VideoTokens(millis, pixels int64) (int64, int64, error) {
	switch {
	case millis < 0:
		return 0, 0, fmt.Errorf("%w: video_millis must be >= 0", api.ErrInvalidRequest)
	case pixels < 0:
		return 0, 0, fmt.Errorf("%w: video_pixels must be >= 0", api.ErrInvalidRequest)
	}
	duration := millis
	if duration == 0 {
		duration = defaultReferenceVideoMillis
	}
	frame := pixels
	if frame == 0 {
		frame = referenceVideoPixels
	}

	numerator, err := CheckedMul(duration, frame)
	if err != nil {
		return 0, 0, err
	}
	numerator, err = CheckedMul(numerator, videoFrameRate)
	if err != nil {
		return 0, 0, err
	}
	formula, err := ceilDiv(numerator, videoTokenDivisor)
	if err != nil {
		return 0, 0, err
	}
	headroomProduct, err := CheckedMul(formula, BasisPointsDenominator+videoHeadroomBPS)
	if err != nil {
		return 0, 0, err
	}
	headroom, err := ceilDiv(headroomProduct, BasisPointsDenominator)
	if err != nil {
		return 0, 0, err
	}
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
		base = DefaultMultiplierBPS
	}
	extra := extraBPS
	if extra == 0 {
		extra = DefaultMultiplierBPS
	}
	fused, err := CheckedMul(base, extra)
	if err != nil {
		return 0, err
	}
	fused = fused / BasisPointsDenominator
	if fused <= 0 || fused > MaxMultiplierBPS {
		return 0, fmt.Errorf("%w: combined multiplier %d is above the %d ceiling", api.ErrInvalidRequest, fused, MaxMultiplierBPS)
	}
	return fused, nil
}

// Quote is the single pricing entry of the capability. It normalizes the
// capability and billing mode, validates the mode-independent money inputs and
// dispatches to the token, fixed or per_second formula. Every formula applies
// the fused multiplier once with a floor division, matching order.PlanSettle.
//
// Billing mode defaults and capability sets (also documented on
// api.QuoteRequest.BillingMode):
//   - token: text and video, the default for both when BillingMode is empty.
//   - fixed: text, image, video and audio; the default for image.
//   - per_second: video and audio only; audio has no default mode.
func Quote(req api.QuoteRequest) (api.BillingQuote, error) {
	capability, err := normalizeCapability(req.Capability)
	if err != nil {
		return api.BillingQuote{}, err
	}
	mode, err := resolveBillingMode(req.BillingMode, capability)
	if err != nil {
		return api.BillingQuote{}, err
	}
	if err := validateMoney(req); err != nil {
		return api.BillingQuote{}, err
	}
	switch mode {
	case BillingModeToken:
		switch capability {
		case "text":
			return quoteText(req)
		case "video":
			return quoteVideo(req)
		}
		return api.BillingQuote{}, fmt.Errorf("%w: token billing prices only text and video, not %q", api.ErrInvalidRequest, capability)
	case BillingModeFixed:
		return quoteFixed(req, capability)
	case BillingModePerSecond:
		return quotePerSecond(req, capability)
	default:
		// resolveBillingMode never returns another mode; keep the switch total
		// so a future mode cannot silently fall through to a token price.
		return api.BillingQuote{}, fmt.Errorf("%w: billing mode %q has no pricing formula", api.ErrInvalidRequest, mode)
	}
}

// normalizeCapability trims, lowercases and checks the capability against the
// closed set this capability can price. An empty or unknown capability is a
// caller mistake, never a default text request.
func normalizeCapability(raw string) (string, error) {
	capability := strings.ToLower(strings.TrimSpace(raw))
	switch capability {
	case "text", "image", "video", "audio":
		return capability, nil
	}
	return "", fmt.Errorf("%w: capability %q has no pricing formula", api.ErrInvalidRequest, raw)
}

// CanonicalBillingMode maps a non-empty mode spelling onto the canonical value
// both the quote and the stored order use. It trims, folds case and resolves the
// legacy fixed_request alias to fixed; ok is false for an empty or unknown
// spelling. Defaults stay with the caller because an empty quote mode depends on
// the capability while an empty stored order mode means token.
func CanonicalBillingMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case BillingModeToken:
		return BillingModeToken, true
	case BillingModeFixed, billingModeFixedAlias:
		return BillingModeFixed, true
	case BillingModePerSecond:
		return BillingModePerSecond, true
	}
	return "", false
}

// resolveBillingMode maps the request mode onto its canonical value. Empty
// means token for text/video and fixed for image; audio has no default because
// it has no token formula. fixed_request is accepted as the legacy spelling of
// fixed and is always canonicalized.
func resolveBillingMode(raw, capability string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		switch capability {
		case "text", "video":
			return BillingModeToken, nil
		case "image":
			return BillingModeFixed, nil
		}
		return "", fmt.Errorf("%w: capability %q needs an explicit billing_mode (fixed or per_second)", api.ErrInvalidRequest, capability)
	}
	if mode, ok := CanonicalBillingMode(raw); ok {
		return mode, nil
	}
	return "", fmt.Errorf("%w: unknown billing_mode %q", api.ErrInvalidRequest, raw)
}

// quoteText prices prompt + completion tokens and records both components. The
// text formula is unchanged: prompt tokens seed the estimate, output tokens are
// resolved and both are multiplied once by the fused multiplier.
func quoteText(req api.QuoteRequest) (api.BillingQuote, error) {
	output, err := ResolveOutputTokens(req.MaxOutputTokens)
	if err != nil {
		return api.BillingQuote{}, err
	}
	multiplier, err := CombineMultiplier(req.BaseMultiplierBPS, req.MultiplierBPS)
	if err != nil {
		return api.BillingQuote{}, err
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
	quote := api.BillingQuote{
		Capability:               "text",
		BillingMode:              BillingModeToken,
		OutputTokens:             output,
		Quantity:                 prompt + output,
		MultiplierBPS:            multiplier,
		PriceCurrency:            req.PriceCurrency,
		CurrencyRateMicrocredits: req.CurrencyRateMicrocredits,
	}
	promptLine, err := line("prompt_tokens", prompt, inputUnit)
	if err != nil {
		return api.BillingQuote{}, err
	}
	outputLine, err := line("output_tokens", output, outputUnit)
	if err != nil {
		return api.BillingQuote{}, err
	}
	quote.Lines = append(quote.Lines, promptLine, outputLine)
	if err := finish(&quote, multiplier); err != nil {
		return api.BillingQuote{}, err
	}
	return quote, nil
}

// quoteVideo prices the Seedance formula plus its headroom. The video formula
// is unchanged: formula tokens and the 10% headroom are billed at the flat or
// output tier price and multiplied once by the fused multiplier.
func quoteVideo(req api.QuoteRequest) (api.BillingQuote, error) {
	formula, headroom, err := VideoTokens(req.VideoMillis, req.VideoPixels)
	if err != nil {
		return api.BillingQuote{}, err
	}
	multiplier, err := CombineMultiplier(req.BaseMultiplierBPS, req.MultiplierBPS)
	if err != nil {
		return api.BillingQuote{}, err
	}

	unit := req.TokenMicrocredits
	if hasTierPrices(req) {
		// Video output is billed at the output tier only.
		unit = req.OutputTokenPriceMicrocredits
	}
	extra, err := CheckedSub(headroom, formula)
	if err != nil {
		return api.BillingQuote{}, err
	}
	quote := api.BillingQuote{
		Capability:               "video",
		BillingMode:              BillingModeToken,
		OutputTokens:             headroom,
		Quantity:                 headroom,
		MultiplierBPS:            multiplier,
		PriceCurrency:            req.PriceCurrency,
		CurrencyRateMicrocredits: req.CurrencyRateMicrocredits,
	}
	formulaLine, err := line("video_formula_tokens", formula, unit)
	if err != nil {
		return api.BillingQuote{}, err
	}
	headroomLine, err := line("video_headroom_tokens", extra, unit)
	if err != nil {
		return api.BillingQuote{}, err
	}
	quote.Lines = append(quote.Lines, formulaLine, headroomLine)
	if err := finish(&quote, multiplier); err != nil {
		return api.BillingQuote{}, err
	}
	return quote, nil
}

// quoteFixed prices a fixed request: the unit price times the billable
// quantity. Image uses ImageCount (0 means 1; 1..20), every other capability
// is one request. Quantity, DurationMillis and ImageCount on a non-image
// capability belong to another mode or capability and are ignored, matching
// how the text and video token formulas ignore each other's fields.
func quoteFixed(req api.QuoteRequest, capability string) (api.BillingQuote, error) {
	quantity := int64(1)
	if capability == "image" {
		count, err := resolveImageCount(req.ImageCount)
		if err != nil {
			return api.BillingQuote{}, err
		}
		quantity = count
	}
	multiplier, err := CombineMultiplier(req.BaseMultiplierBPS, req.MultiplierBPS)
	if err != nil {
		return api.BillingQuote{}, err
	}
	quote := api.BillingQuote{
		Capability:               capability,
		BillingMode:              BillingModeFixed,
		Quantity:                 quantity,
		UnitPriceMicrocredits:    req.UnitPriceMicrocredits,
		MultiplierBPS:            multiplier,
		PriceCurrency:            req.PriceCurrency,
		CurrencyRateMicrocredits: req.CurrencyRateMicrocredits,
	}
	fixedLine, err := line("fixed", quantity, req.UnitPriceMicrocredits)
	if err != nil {
		return api.BillingQuote{}, err
	}
	quote.Lines = append(quote.Lines, fixedLine)
	if err := finish(&quote, multiplier); err != nil {
		return api.BillingQuote{}, err
	}
	return quote, nil
}

// quotePerSecond prices video and audio by the second. The billed seconds are
// Quantity when it is positive, otherwise ceil(DurationMillis/1000) without
// overflowing near MaxInt64. ImageCount belongs to fixed image pricing and is
// ignored here.
func quotePerSecond(req api.QuoteRequest, capability string) (api.BillingQuote, error) {
	if capability != "video" && capability != "audio" {
		return api.BillingQuote{}, fmt.Errorf("%w: per_second billing prices only video and audio, not %q", api.ErrInvalidRequest, capability)
	}
	seconds, err := resolveBillingSeconds(req)
	if err != nil {
		return api.BillingQuote{}, err
	}
	multiplier, err := CombineMultiplier(req.BaseMultiplierBPS, req.MultiplierBPS)
	if err != nil {
		return api.BillingQuote{}, err
	}
	quote := api.BillingQuote{
		Capability:               capability,
		BillingMode:              BillingModePerSecond,
		Quantity:                 seconds,
		UnitPriceMicrocredits:    req.UnitPriceMicrocredits,
		MultiplierBPS:            multiplier,
		PriceCurrency:            req.PriceCurrency,
		CurrencyRateMicrocredits: req.CurrencyRateMicrocredits,
	}
	perSecondLine, err := line("per_second", seconds, req.UnitPriceMicrocredits)
	if err != nil {
		return api.BillingQuote{}, err
	}
	quote.Lines = append(quote.Lines, perSecondLine)
	if err := finish(&quote, multiplier); err != nil {
		return api.BillingQuote{}, err
	}
	return quote, nil
}

// resolveImageCount applies the fixed image quantity rules: 0 defaults to one
// image, 1..20 is billed as given, everything else is refused.
func resolveImageCount(count int) (int64, error) {
	switch {
	case count == 0:
		return defaultImageCount, nil
	case count < 1 || count > maxImageCount:
		return 0, fmt.Errorf("%w: image_count %d is outside 1..%d", api.ErrInvalidRequest, count, maxImageCount)
	default:
		return int64(count), nil
	}
}

// resolveBillingSeconds applies the per_second quantity rules: a positive
// Quantity wins, otherwise a positive DurationMillis is rounded up to seconds.
// Negative inputs are always refused, and a request that names neither is
// refused rather than priced as zero seconds.
func resolveBillingSeconds(req api.QuoteRequest) (int64, error) {
	if req.Quantity < 0 {
		return 0, fmt.Errorf("%w: quantity must be >= 0", api.ErrInvalidRequest)
	}
	if req.DurationMillis < 0 {
		return 0, fmt.Errorf("%w: duration_millis must be >= 0", api.ErrInvalidRequest)
	}
	if req.Quantity > 0 {
		return req.Quantity, nil
	}
	if req.DurationMillis > 0 {
		return CeilSeconds(req.DurationMillis), nil
	}
	return 0, fmt.Errorf("%w: per_second billing needs quantity or duration_millis > 0", api.ErrInvalidRequest)
}

// CeilSeconds rounds a millisecond duration up to whole seconds. The
// quotient/remainder form is the single implementation shared by the quote and
// order.PlanSettle: adding 999 to a duration near MaxInt64 would overflow
// int64. Callers pass a positive duration; a non-positive value yields 0.
func CeilSeconds(millis int64) int64 {
	if millis <= 0 {
		return 0
	}
	seconds := millis / millisPerSecond
	if millis%millisPerSecond != 0 {
		seconds++
	}
	return seconds
}

// hasTierPrices switches a quote to the four-tier text prices when any tier is
// non-zero. All four zero keeps the old flat TokenMicrocredits quote.
func hasTierPrices(req api.QuoteRequest) bool {
	return req.InputTokenPriceMicrocredits != 0 ||
		req.OutputTokenPriceMicrocredits != 0 ||
		req.CachedTokenPriceMicrocredits != 0 ||
		req.CacheWriteTokenPriceMicrocredits != 0
}

// validateMoney rejects any negative money input. This runs for every mode: a
// price or currency rate snapshot must never carry a negative value, whether
// the selected formula reads that field or not.
func validateMoney(req api.QuoteRequest) error {
	amounts := []struct {
		name  string
		value int64
	}{
		{"token_microcredits", req.TokenMicrocredits},
		{"input_token_price_microcredits", req.InputTokenPriceMicrocredits},
		{"output_token_price_microcredits", req.OutputTokenPriceMicrocredits},
		{"cached_token_price_microcredits", req.CachedTokenPriceMicrocredits},
		{"cache_write_token_price_microcredits", req.CacheWriteTokenPriceMicrocredits},
		{"unit_price_microcredits", req.UnitPriceMicrocredits},
		{"currency_rate_microcredits", req.CurrencyRateMicrocredits},
	}
	for _, amount := range amounts {
		if amount.value < 0 {
			return fmt.Errorf("%w: %s must be >= 0", api.ErrInvalidRequest, amount.name)
		}
	}
	return nil
}

// finish sums the component lines, applies the multiplier and appends the
// multiplier row so the breakdown always adds up to the total. Sums and
// products are checked for overflow.
func finish(quote *api.BillingQuote, multiplierBPS int64) error {
	subtotal := int64(0)
	for i := range quote.Lines {
		next, err := CheckedAdd(subtotal, quote.Lines[i].Microcredits)
		if err != nil {
			return err
		}
		subtotal = next
	}
	product, err := CheckedMul(subtotal, multiplierBPS)
	if err != nil {
		return err
	}
	delta := product / BasisPointsDenominator
	total, err := CheckedSub(delta, subtotal)
	if err != nil {
		return err
	}
	if total != 0 {
		quote.Lines = append(quote.Lines, api.QuoteLine{
			Label:            "multiplier",
			Quantity:         multiplierBPS,
			UnitMicrocredits: 0,
			Microcredits:     total,
		})
	}
	quote.Microcredits = delta
	return nil
}

func line(label string, quantity int64, unit int64) (api.QuoteLine, error) {
	amount, err := CheckedMul(quantity, unit)
	if err != nil {
		return api.QuoteLine{}, err
	}
	return api.QuoteLine{Label: label, Quantity: quantity, UnitMicrocredits: unit, Microcredits: amount}, nil
}

func ceilDiv(numerator, denominator int64) (int64, error) {
	if denominator <= 0 {
		return 0, overflowError("ceil division denominator")
	}
	sum, err := CheckedAdd(numerator, denominator-1)
	if err != nil {
		return 0, err
	}
	return sum / denominator, nil
}
