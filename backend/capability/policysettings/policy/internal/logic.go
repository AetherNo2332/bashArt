// Package internal holds the pure decode and validation rules of the policy
// composites: one strict decoder and the shared length/bound helper.
// Everything is fail-closed — a wrong JSON shape returns a classified error,
// never a zero value that the caller could read as "configured".
package internal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"bashart/backend/capability/policysettings/api"
)

// DecodeStrict decodes raw into a struct, refusing unknown fields so a
// misspelled or stale field fails closed instead of being silently dropped.
func DecodeStrict[T any](raw json.RawMessage) (T, error) {
	var out T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, fmt.Errorf("%w: %v", api.ErrInvalidValue, err)
	}
	return out, nil
}

// RuneLength counts runes, the same unit the old code base used for text
// bounds so a multibyte character counts once.
func RuneLength(s string) int { return utf8.RuneCountInString(s) }
