package internal

import (
	"encoding/json"
	"strings"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/credential"
	"bashart/backend/foundation/id"
)

// FindCatalog resolves a channel id against the manifest-derived catalog. An
// unknown id is ErrChannelNotFound: there is no second, hand-written channel
// list to fall back to.
func FindCatalog(catalog []api.ChannelCatalogView, channelID string) (api.ChannelCatalogView, error) {
	want := strings.TrimSpace(channelID)
	for _, entry := range catalog {
		if entry.ID == want {
			return entry, nil
		}
	}
	return api.ChannelCatalogView{}, ChannelNotFound("channel %q is not in the catalog", want)
}

// EffectiveCloseMinutes resolves the auto-close minutes of a write: a
// non-positive value takes the manifest default, then the result must satisfy
// min <= x <= max. This is the single expiry-policy gate shared by a config
// save and an enable flip.
func EffectiveCloseMinutes(policy api.ChannelExpiryPolicy, minutes int) (int, error) {
	if minutes <= 0 {
		minutes = policy.DefaultMinutes
	}
	if minutes < policy.MinMinutes || minutes > policy.MaxMinutes {
		return 0, ConfigInvalid("close_after_minutes %d is outside [%d, %d]", minutes, policy.MinMinutes, policy.MaxMinutes)
	}
	return minutes, nil
}

// ValidateValues rejects values that do not match the manifest declarations:
// an unknown field name, a select value outside its options, or a
// tags-multiselect with a tag outside its options. Empty values are allowed
// here; the required-field gate runs on the merged set in CheckRequired.
func ValidateValues(entry api.ChannelCatalogView, values map[string]string) error {
	declared := make(map[string]api.ChannelConfigField, len(entry.Fields))
	for _, field := range entry.Fields {
		declared[field.Name] = field
	}
	for name, value := range values {
		field, ok := declared[name]
		if !ok {
			return ConfigInvalid("channel %s has no field %q", entry.ID, name)
		}
		if value == "" {
			continue
		}
		switch field.Type {
		case "select":
			if !contains(field.Options, value) {
				return ConfigInvalid("field %q of channel %s has value %q outside its options", name, entry.ID, value)
			}
		case "tags-multiselect":
			for _, tag := range strings.Split(value, ",") {
				tag = strings.TrimSpace(tag)
				if tag != "" && !contains(field.Options, tag) {
					return ConfigInvalid("field %q of channel %s has tag %q outside its options", name, entry.ID, tag)
				}
			}
		}
	}
	return nil
}

// MergeValues combines the previous version's decoded values with an incoming
// write. Manifest defaults fill fields that have never been written. A secret
// field with an empty incoming value keeps its previous (or default) value; a
// non-secret field with an empty incoming value is an explicit clear.
func MergeValues(entry api.ChannelCatalogView, old map[string]string, incoming map[string]string) map[string]string {
	merged := make(map[string]string, len(entry.Fields))
	for _, field := range entry.Fields {
		merged[field.Name] = field.Default
	}
	for name, value := range old {
		merged[name] = value
	}
	secret := make(map[string]bool, len(entry.Fields))
	for _, field := range entry.Fields {
		secret[field.Name] = field.Secret
	}
	for name, value := range incoming {
		if value == "" && secret[name] {
			continue
		}
		merged[name] = value
	}
	return merged
}

// CheckRequired fails if any required field of a channel is empty. Enable and
// a full config save both call it: a channel is never enabled half-configured.
func CheckRequired(entry api.ChannelCatalogView, values map[string]string) error {
	for _, field := range entry.Fields {
		if field.Required && strings.TrimSpace(values[field.Name]) == "" {
			return ConfigInvalid("channel %s requires field %q", entry.ID, field.Name)
		}
	}
	return nil
}

// SealValues builds the stored cipher JSON and the canonical plaintext digest.
// Each secret field is sealed with the association channelID+"."+fieldName so
// a token cannot be replayed under a different field or channel; non-secret
// values are stored verbatim (they are configuration, not credentials). The
// digest is over the canonical plaintext JSON, so a version can be verified
// without opening any token.
func SealValues(key []byte, channelID string, declared []api.ChannelConfigField, values map[string]string) (cipher string, digest string, err error) {
	stored := make(map[string]string, len(values))
	for name, value := range values {
		stored[name] = value
	}
	for _, field := range declared {
		if !field.Secret {
			continue
		}
		value := stored[field.Name]
		if value == "" {
			continue
		}
		token, sealErr := credential.Seal(key, channelID+"."+field.Name, value)
		if sealErr != nil {
			return "", "", SealError(sealErr)
		}
		stored[field.Name] = token
	}
	cipherBytes, err := json.Marshal(stored)
	if err != nil {
		return "", "", SealError(err)
	}
	plainBytes, err := json.Marshal(values)
	if err != nil {
		return "", "", SealError(err)
	}
	return string(cipherBytes), id.HashHex("payment.channel.config", string(plainBytes)), nil
}

// DecodeCipher opens the stored JSON map without decrypting it. It is used by
// the masked read to learn which secret fields are configured (a sealed token
// is present) while keeping their plaintext invisible.
func DecodeCipher(cipher string) (map[string]string, error) {
	if strings.TrimSpace(cipher) == "" {
		return map[string]string{}, nil
	}
	var values map[string]string
	if err := json.Unmarshal([]byte(cipher), &values); err != nil {
		return nil, SealError(err)
	}
	if values == nil {
		values = map[string]string{}
	}
	return values, nil
}

// DecodeValues returns the plaintext config map, opening the sealed secret
// fields with their per-field association. The probe path uses this so the
// provider adapter receives real credentials, never tokens.
func DecodeValues(key []byte, channelID string, declared []api.ChannelConfigField, cipher string) (map[string]string, error) {
	stored, err := DecodeCipher(cipher)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(stored))
	for name, value := range stored {
		out[name] = value
	}
	for _, field := range declared {
		if !field.Secret {
			continue
		}
		token := out[field.Name]
		if token == "" {
			continue
		}
		plain, openErr := credential.Open(key, channelID+"."+field.Name, token)
		if openErr != nil {
			return nil, SealError(openErr)
		}
		out[field.Name] = plain
	}
	return out, nil
}

// MaskView builds the administrator-facing config view from a catalog entry
// and a persisted record. Secret fields carry no value: only Configured marks
// whether a sealed token exists. Non-secret fields carry their real value and
// the manifest declaration (type/required/options/default).
func MaskView(entry api.ChannelCatalogView, record api.ChannelConfigRecord, cipherValues map[string]string) api.ChannelConfigView {
	declared := make([]api.ChannelConfigField, 0, len(entry.Fields))
	for _, field := range entry.Fields {
		view := api.ChannelConfigField{
			Name:     field.Name,
			Type:     field.Type,
			Secret:   field.Secret,
			Required: field.Required,
			Default:  field.Default,
			Options:  append([]string(nil), field.Options...),
		}
		stored := cipherValues[field.Name]
		view.Configured = strings.TrimSpace(stored) != ""
		if !field.Secret {
			view.Value = stored
		}
		declared = append(declared, view)
	}
	status := "unconfigured"
	if CheckRequired(entry, cipherValues) == nil {
		status = "disabled"
		if record.Enabled {
			status = "available"
		}
	}
	return api.ChannelConfigView{
		ChannelID:         record.ChannelID,
		Enabled:           record.Enabled,
		Version:           record.Version,
		CloseAfterMinutes: record.CloseAfterMinutes,
		Fields:            declared,
		Status:            status,
		UpdatedAt:         record.UpdatedAt,
		UpdatedBy:         record.UpdatedBy,
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
