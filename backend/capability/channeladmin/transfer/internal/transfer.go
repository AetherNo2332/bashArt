package internal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/capability/channeladmin/api"
)

// Deps is the empty dependency statement.
type Deps struct{}

// T holds no mutable state.
type T struct{}

// New builds the pure envelope codec.
func New(deps Deps) (*T, error) { return &T{}, nil }

// IsAcceptedFormat admits only the two known export labels, fail-closed.
func (t *T) IsAcceptedFormat(format string) bool {
	switch strings.TrimSpace(format) {
	case api.FormatBashart, api.FormatLegacyYingce:
		return true
	default:
		return false
	}
}

// ValidateEnvelope checks every invariant that makes an envelope safe to import:
// accepted format, supported version, non-empty bounded channel set, unique
// non-empty channel names, and bounded model sets with required identity.
func (t *T) ValidateEnvelope(payload api.ChannelTransferFile) error {
	if !t.IsAcceptedFormat(payload.Format) {
		return fmt.Errorf("%w: unaccepted format %q", api.ErrInvalidTransfer, payload.Format)
	}
	if payload.Version != api.TransferVersion {
		return fmt.Errorf("%w: unsupported version %d", api.ErrInvalidTransfer, payload.Version)
	}
	if len(payload.Channels) == 0 {
		return fmt.Errorf("%w: no channels", api.ErrInvalidTransfer)
	}
	if len(payload.Channels) > api.MaxTransferChannels {
		return fmt.Errorf("%w: too many channels (%d > %d)", api.ErrInvalidTransfer, len(payload.Channels), api.MaxTransferChannels)
	}
	seen := make(map[string]bool, len(payload.Channels))
	for _, channel := range payload.Channels {
		name := strings.TrimSpace(channel.Name)
		if name == "" {
			return fmt.Errorf("%w: unnamed channel", api.ErrInvalidTransfer)
		}
		if seen[name] {
			return fmt.Errorf("%w: duplicate channel name %q", api.ErrInvalidTransfer, name)
		}
		seen[name] = true
		if strings.TrimSpace(channel.BaseURL) == "" {
			return fmt.Errorf("%w: channel %q has empty baseUrl", api.ErrInvalidTransfer, name)
		}
		if len(channel.Models) > api.MaxTransferModelsPerChannel {
			return fmt.Errorf("%w: channel %q has too many models (%d > %d)", api.ErrInvalidTransfer, name, len(channel.Models), api.MaxTransferModelsPerChannel)
		}
		for _, model := range channel.Models {
			if strings.TrimSpace(model.ModelKey) == "" {
				return fmt.Errorf("%w: channel %q has a model with empty modelKey", api.ErrInvalidTransfer, name)
			}
			if strings.TrimSpace(model.Capability) == "" || strings.TrimSpace(model.Protocol) == "" {
				return fmt.Errorf("%w: model %q needs capability and protocol", api.ErrInvalidTransfer, model.ModelKey)
			}
		}
	}
	return nil
}

// Encode writes a canonical, deterministic JSON envelope. Field order follows
// struct declaration order; no credentials are present in the wire DTOs.
func (t *T) Encode(payload api.ChannelTransferFile) ([]byte, error) {
	if err := t.ValidateEnvelope(payload); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return nil, fmt.Errorf("%w: encode: %v", api.ErrInvalidTransfer, err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Decode parses and validates an envelope. Unknown fields are ignored so the
// current schema can read legacy files with extra fields.
func (t *T) Decode(raw []byte) (api.ChannelTransferFile, error) {
	var payload api.ChannelTransferFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&payload); err != nil {
		return api.ChannelTransferFile{}, fmt.Errorf("%w: decode: %v", api.ErrInvalidTransfer, err)
	}
	if err := t.ValidateEnvelope(payload); err != nil {
		return api.ChannelTransferFile{}, err
	}
	return payload, nil
}
