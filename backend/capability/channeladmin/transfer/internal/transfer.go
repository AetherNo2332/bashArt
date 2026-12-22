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
// intentionally unvalidated: it is a provenance hint, not a safety gate, and
// legacy deployments have emitted several different labels for the same schema.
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
// current schema can read legacy files with extra fields. Structured JSON
// fields from legacy exports are normalized before decoding into the DTO.
func (t *T) Decode(raw []byte) (api.ChannelTransferFile, error) {
	normalized, err := normalizeLegacy(raw)
	if err != nil {
		return api.ChannelTransferFile{}, fmt.Errorf("%w: decode: %v", api.ErrInvalidTransfer, err)
	}
	var payload api.ChannelTransferFile
	dec := json.NewDecoder(bytes.NewReader(normalized))
	if err := dec.Decode(&payload); err != nil {
		return api.ChannelTransferFile{}, fmt.Errorf("%w: decode: %v", api.ErrInvalidTransfer, err)
	}
	if err := t.ValidateEnvelope(payload); err != nil {
		return api.ChannelTransferFile{}, err
	}
	return payload, nil
}

// normalizeLegacy materializes structured JSON values in legacy export files
// into the JSON-string fields expected by the transfer DTOs. Legacy exports
// carry tags as an array and capabilityConfig/selector/tokenPriceRules as
// objects, while this deployment holds them as compact JSON strings. Files
// emitted by this deployment already carry strings and pass through unchanged.
func normalizeLegacy(raw []byte) ([]byte, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	channels, ok := doc["channels"]
	if !ok {
		return raw, nil
	}
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(channels, &list); err != nil {
		return nil, err
	}
	changed := false
	for _, ch := range list {
		models, ok := ch["models"]
		if !ok {
			continue
		}
		var ms []map[string]json.RawMessage
		if err := json.Unmarshal(models, &ms); err != nil {
			return nil, err
		}
		for _, m := range ms {
			for _, key := range []string{"tags", "capabilityConfig"} {
				hit, err := stringifyLegacyField(m, key)
				if err != nil {
					return nil, err
				}
				changed = changed || hit
			}
			tiers, ok := m["priceTiers"]
			if !ok {
				continue
			}
			var ts []map[string]json.RawMessage
			if err := json.Unmarshal(tiers, &ts); err != nil {
				return nil, err
			}
			for _, tier := range ts {
				for _, key := range []string{"selector", "tokenPriceRules"} {
					hit, err := stringifyLegacyField(tier, key)
					if err != nil {
						return nil, err
					}
					changed = changed || hit
				}
			}
			encodedTiers, err := json.Marshal(ts)
			if err != nil {
				return nil, err
			}
			m["priceTiers"] = encodedTiers
		}
		encodedModels, err := json.Marshal(ms)
		if err != nil {
			return nil, err
		}
		ch["models"] = encodedModels
	}
	if !changed {
		return raw, nil
	}
	encodedChannels, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	doc["channels"] = encodedChannels
	return json.Marshal(doc)
}

// stringifyLegacyField converts an object or array value into a JSON string
// literal so it decodes into a string-typed DTO field. String values are kept
// as-is; null and absent fields are ignored. Any other JSON kind is rejected.
func stringifyLegacyField(obj map[string]json.RawMessage, key string) (bool, error) {
	v, ok := obj[key]
	if !ok {
		return false, nil
	}
	trimmed := bytes.TrimSpace(v)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return false, nil
	}
	switch trimmed[0] {
	case '"':
		return false, nil
	case '{', '[':
		var compact bytes.Buffer
		if err := json.Compact(&compact, trimmed); err != nil {
			return false, err
		}
		encoded, err := json.Marshal(compact.String())
		if err != nil {
			return false, err
		}
		obj[key] = encoded
		return true, nil
	default:
		return false, fmt.Errorf("%w: field %q must be object, array or string", api.ErrInvalidTransfer, key)
	}
}
