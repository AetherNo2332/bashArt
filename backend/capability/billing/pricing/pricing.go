// Package pricing owns the single pricing implementation of the repository:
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
	MaxMultiplierBPS int64 = 1 << 40
)

// New freezes the (empty) dependency statement.
func New(deps Deps) (*T, error) { return &T{}, nil }

// Quote is the single pricing entry: it dispatches on the request capability
// and billing mode to the token (text/video), fixed or per_second formula. The
// returned BillingMode is canonical ("token", "fixed" or "per_second").
func (t *T) Quote(req api.QuoteRequest) (api.Quote, error) {
	return internal.Quote(req)
}

// CombineMultiplier fuses the capability-wide multiplier with the request one.
func (t *T) CombineMultiplier(baseBPS, extraBPS int64) (int64, error) {
	return internal.CombineMultiplier(baseBPS, extraBPS)
}
