// Package internal holds the pure parsing rules of the snapshot: one lookup
// rule, three decoders and the freeze that makes a read immutable. Everything is
// fail-closed — a missing key or a wrong JSON shape returns a classified error,
// never a zero value.
package internal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/capability/policysettings/api"
)

// nullLiteral is what encoding/json happily decodes into the zero value of every
// target type. It is rejected explicitly so "null" cannot masquerade as
// false / 0 / nil.
const nullLiteral = "null"

// Freeze copies the raw rows so a later mutation of the caller's map cannot
// change a snapshot that is already being parsed, and rejects entries that
// cannot describe a setting at all.
func Freeze(raw map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(raw))
	for key, value := range raw {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: snapshot contains an empty key", api.ErrInvalidKey)
		}
		if len(bytes.TrimSpace(value)) == 0 {
			return nil, fmt.Errorf("%w: %s has no value", api.ErrInvalidValue, trimmed)
		}
		out[trimmed] = value
	}
	return out, nil
}

// Bool decodes one row as a JSON boolean.
func Bool(raw map[string]json.RawMessage, key string) (bool, error) {
	value, err := lookup(raw, key)
	if err != nil {
		return false, err
	}
	var parsed bool
	if err := json.Unmarshal(value, &parsed); err != nil {
		return false, fmt.Errorf("%w: %s is not a JSON boolean", api.ErrInvalidValue, key)
	}
	return parsed, nil
}

// Int64 decodes one row as a JSON integer.
func Int64(raw map[string]json.RawMessage, key string) (int64, error) {
	value, err := lookup(raw, key)
	if err != nil {
		return 0, err
	}
	var parsed int64
	if err := json.Unmarshal(value, &parsed); err != nil {
		return 0, fmt.Errorf("%w: %s is not a JSON integer", api.ErrInvalidValue, key)
	}
	return parsed, nil
}

// Strings decodes one row as a JSON array of strings.
func Strings(raw map[string]json.RawMessage, key string) ([]string, error) {
	value, err := lookup(raw, key)
	if err != nil {
		return nil, err
	}
	var parsed []string
	if err := json.Unmarshal(value, &parsed); err != nil {
		return nil, fmt.Errorf("%w: %s is not a JSON array of strings", api.ErrInvalidValue, key)
	}
	out := make([]string, len(parsed))
	copy(out, parsed)
	return out, nil
}

// String decodes one row as a JSON string.
func String(raw map[string]json.RawMessage, key string) (string, error) {
	value, err := lookup(raw, key)
	if err != nil {
		return "", err
	}
	var parsed string
	if err := json.Unmarshal(value, &parsed); err != nil {
		return "", fmt.Errorf("%w: %s is not a JSON string", api.ErrInvalidValue, key)
	}
	return parsed, nil
}

// lookup applies the single read rule shared by every typed reader: the key must
// be present, non-empty and not JSON null.
func lookup(raw map[string]json.RawMessage, key string) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: key is empty", api.ErrMissingKey)
	}
	value, ok := raw[trimmed]
	if !ok {
		return nil, fmt.Errorf("%w: %s has no row", api.ErrMissingKey, trimmed)
	}
	body := bytes.TrimSpace(value)
	if len(body) == 0 {
		return nil, fmt.Errorf("%w: %s has no value", api.ErrMissingKey, trimmed)
	}
	if string(body) == nullLiteral {
		return nil, fmt.Errorf("%w: %s is JSON null", api.ErrInvalidValue, trimmed)
	}
	return body, nil
}
