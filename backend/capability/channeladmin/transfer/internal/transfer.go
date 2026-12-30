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

// ValidateEnvelope checks every invariant that makes an envelope safe to import:
// supported version, non-empty bounded channel set, unique non-empty channel
// names, and bounded model sets with required identity. The format label is
// intentionally unvalidated: it is a provenance hint, not a safety gate.
func (t *T) ValidateEnvelope(payload api.ChannelTransferFile) error {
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
			return fmt.Errorf("%w: channel %q has empty base_url", api.ErrInvalidTransfer, name)
		}
		if len(channel.Models) > api.MaxTransferModelsPerChannel {
			return fmt.Errorf("%w: channel %q has too many models (%d > %d)", api.ErrInvalidTransfer, name, len(channel.Models), api.MaxTransferModelsPerChannel)
		}
		for _, model := range channel.Models {
			if strings.TrimSpace(model.ModelKey) == "" {
				return fmt.Errorf("%w: channel %q has a model with empty model_key", api.ErrInvalidTransfer, name)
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

// Decode parses and validates an envelope. The canonical wire is snake_case;
// camelCase exports from the previous deployment are normalized onto declared
// DTO names before strict decoding. Unknown keys are still rejected.
func (t *T) Decode(raw []byte) (api.ChannelTransferFile, error) {
	normalized, err := normalizeLegacyEnvelope(raw)
	if err != nil {
		return api.ChannelTransferFile{}, fmt.Errorf("%w: expected a JSON object with channels: %v", api.ErrInvalidTransfer, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(normalized, &doc); err != nil {
		return api.ChannelTransferFile{}, fmt.Errorf("%w: expected a JSON object with channels: %v", api.ErrInvalidTransfer, err)
	}
	channels, ok := doc["channels"]
	if !ok {
		return api.ChannelTransferFile{}, fmt.Errorf("%w: missing channels array (not a channel export file)", api.ErrInvalidTransfer)
	}
	var list []json.RawMessage
	if err := json.Unmarshal(channels, &list); err != nil {
		return api.ChannelTransferFile{}, fmt.Errorf("%w: channels must be an array: %v", api.ErrInvalidTransfer, err)
	}
	var payload api.ChannelTransferFile
	dec := json.NewDecoder(bytes.NewReader(normalized))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		return api.ChannelTransferFile{}, fmt.Errorf("%w: invalid channel export file: %v", api.ErrInvalidTransfer, err)
	}
	if err := t.ValidateEnvelope(payload); err != nil {
		return api.ChannelTransferFile{}, err
	}
	return payload, nil
}
