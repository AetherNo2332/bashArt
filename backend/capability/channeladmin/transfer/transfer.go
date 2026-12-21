// Package transfer owns the portable channel configuration envelope rules:
// format/version gatekeeping, size bounds, credential-free serialization shape
// and wire codec. All rules are deterministic and IO-free; persistence and
// upsert orchestration live in the channeladmin Module.
package transfer

import (
	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/transfer/internal"
)

const (
	// FormatBashart is the envelope format this deployment emits.
	FormatBashart = api.FormatBashart
	// FormatLegacyYingce is accepted on import for wire compatibility with the
	// legacy "yingce.system-channels" export files. It is never emitted.
	FormatLegacyYingce = api.FormatLegacyYingce
	// Version is the current envelope schema version.
	Version = api.TransferVersion
	// MaxChannels / MaxModelsPerChannel are import size bounds.
	MaxChannels          = api.MaxTransferChannels
	MaxModelsPerChannel  = api.MaxTransferModelsPerChannel
)

// Deps is intentionally empty: envelope rules are pure.
type Deps struct{}

// T validates, encodes and decodes channel transfer envelopes.
type T struct {
	inner *internal.T
}

// New builds the pure envelope codec.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// IsAcceptedFormat reports whether the format label is admitted on import.
func (t *T) IsAcceptedFormat(format string) bool { return t.inner.IsAcceptedFormat(format) }

// ValidateEnvelope checks format/version/size/name invariants. It returns
// api.ErrInvalidTransfer for any violation.
func (t *T) ValidateEnvelope(payload api.ChannelTransferFile) error {
	return t.inner.ValidateEnvelope(payload)
}

// Encode serializes an envelope to canonical JSON bytes.
func (t *T) Encode(payload api.ChannelTransferFile) ([]byte, error) {
	return t.inner.Encode(payload)
}

// Decode parses and validates an envelope from JSON bytes.
func (t *T) Decode(raw []byte) (api.ChannelTransferFile, error) {
	return t.inner.Decode(raw)
}
