// Package pricing owns the single pricing formula of the repository: text
// token estimation, the Seedance video formula and multiplier fusion. It is a
// pure function of its input — zero ports, zero IO, zero state — so the same
// numbers come out of a unit test and out of production.
package pricing

import (
	"strings"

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

// QuoteText prices a text completion with the (runes+3)/4 estimate.
func (t *T) QuoteText(req api.QuoteRequest) (api.Quote, error) {
	return internal.QuoteText(req)
}

// QuoteVideo prices a Seedance video with the millis*pixels*24 formula plus the
// 10% headroom.
func (t *T) QuoteVideo(req api.QuoteRequest) (api.Quote, error) {
	if strings.EqualFold(strings.TrimSpace(req.Capability), "image") {
		return internal.QuoteImage(req)
	}
	return internal.QuoteVideo(req)
}

// CombineMultiplier fuses the capability-wide multiplier with the request one.
func (t *T) CombineMultiplier(baseBPS, extraBPS int64) (int64, error) {
	return internal.CombineMultiplier(baseBPS, extraBPS)
}
