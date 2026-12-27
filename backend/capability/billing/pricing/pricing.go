// axis: billing.pricing | root: T

// Package pricing holds the single pricing implementation of the repository:
// token quotes (text and the Seedance video formula), fixed-price quotes,
// per-second quotes and multiplier fusion. It is a pure function of its input —
// zero ports, zero IO, zero state — so the same numbers come out of a unit
// test and out of production.
package pricing

import (
	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/pricing/internal"
)

// Deps is intentionally empty: pricing needs no external capability. The
// struct exists because every invariant subpackage is constructed through
// New(Deps) and validated by the assembly step, never by a global.
type Deps struct{}

// T is the pricing facade. It is stateless and safe for concurrent use.
type T struct{}

const (
	// CreditScale is the fixed-point scale of every amount in the capability:
	// one credit is 1_000_000 microcredits. No amount is ever a float.
	CreditScale int64 = 1_000_000
	// DefaultMaxOutputTokens is used when a text request leaves the cap unset.
	DefaultMaxOutputTokens int64 = 4096
	// MaxOutputTokens is the hard price ceiling of one text completion.
	MaxOutputTokens int64 = 131072
	// DefaultReferenceVideoMillis is the reference duration used when a video
	// request does not know its duration.
	DefaultReferenceVideoMillis int64 = 15_000
	// VideoHeadroomBPS is the 10% safety margin added on top of the video
	// formula tokens.
	VideoHeadroomBPS int64 = 1000
	// MaxMultiplierBPS bounds the fused multiplier: 1<<40 (about 1.1e12) is
	// already absurd, anything above it is a configuration bug, not a price.
	// The quote and the order state machine share this single ceiling.
	MaxMultiplierBPS int64 = internal.MaxMultiplierBPS
	// DefaultMultiplierBPS is the 1.0x multiplier used when a request leaves
	// the multiplier unset (zero).
	DefaultMultiplierBPS int64 = internal.DefaultMultiplierBPS
	// BasisPointsDenominator is the 10000 scale every multiplier is applied on.
	BasisPointsDenominator int64 = internal.BasisPointsDenominator
	// Billing modes accepted and reported by Quote, matching the canonical
	// values order.NormalizeBillingMode stores. The legacy fixed_request alias
	// is accepted only as input by CanonicalBillingMode; it is never reported
	// or persisted.
	BillingModeToken     = internal.BillingModeToken
	BillingModeFixed     = internal.BillingModeFixed
	BillingModePerSecond = internal.BillingModePerSecond
)

// New freezes the (empty) dependency statement.
func New(deps Deps) (*T, error) { return &T{}, nil }

// Quote is the single pricing entry: it dispatches on the request capability
// and billing mode to the token (text/video), fixed or per_second formula. The
// returned BillingMode is canonical ("token", "fixed" or "per_second").
func (t *T) Quote(req api.QuoteRequest) (api.BillingQuote, error) {
	return internal.Quote(req)
}

// CombineMultiplier fuses the capability-wide multiplier with the request one.
func (t *T) CombineMultiplier(baseBPS, extraBPS int64) (int64, error) {
	return internal.CombineMultiplier(baseBPS, extraBPS)
}

// CanonicalBillingMode maps a non-empty billing-mode spelling onto the
// canonical value ("token", "fixed" or "per_second"), accepting the legacy
// fixed_request alias as fixed. ok is false for an empty or unknown spelling.
// It is the single mode vocabulary shared by Quote and order.NormalizeBillingMode.
func CanonicalBillingMode(raw string) (string, bool) {
	return internal.CanonicalBillingMode(raw)
}

// CeilSeconds rounds a millisecond duration up to whole seconds without
// overflowing near MaxInt64. It is the single rounding rule shared by Quote's
// per_second quantity and order.PlanSettle's per_second charge.
func CeilSeconds(millis int64) int64 {
	return internal.CeilSeconds(millis)
}

// CheckedMul multiplies two int64 microcredit values and fails closed on
// overflow with a classified error; it never silently truncates.
func CheckedMul(a, b int64) (int64, error) { return internal.CheckedMul(a, b) }

// CheckedAdd adds two int64 microcredit values and fails closed on overflow.
func CheckedAdd(a, b int64) (int64, error) { return internal.CheckedAdd(a, b) }

// CheckedSub subtracts b from a and fails closed on overflow.
func CheckedSub(a, b int64) (int64, error) { return internal.CheckedSub(a, b) }

// CheckNonNegativeMicrocredits validates a non-negative int64 microcredit amount
// (reserve, settlement, refund, top-up): negative values and values above the
// api.MaxMicrocredits ceiling are rejected with a classified error.
func CheckNonNegativeMicrocredits(amount int64) error { return internal.CheckNonNegativeMicrocredits(amount) }

// CheckSignedMicrocredits validates a signed int64 microcredit amount (wallet
// grant / dock): values outside the symmetric [-MaxMicrocredits, MaxMicrocredits]
// range are rejected with a classified error.
func CheckSignedMicrocredits(amount int64) error { return internal.CheckSignedMicrocredits(amount) }

// ApplyMultiplier applies a basis-point multiplier to an amount: amount*bps /
// 10000 with floor division, checked for overflow. bps == 0 means 1.0x.
func ApplyMultiplier(amount, bps int64) (int64, error) {
	return internal.ApplyMultiplier(amount, bps)
}
