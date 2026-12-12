// Package eventbus is the transport-only event channel layer for the backend.
//
// It provides scoped publish/subscribe fan-out, opaque cursors, bounded replay,
// deduplication, and SSE/WebSocket framing. Envelopes travel verbatim: sequence,
// revision, and payload semantics belong to the domain that owns the channel,
// never to this package.
package eventbus

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxScopeLength = 512

// ErrInvalidScope rejects a scope that cannot safely identify an isolated
// channel. Callers must build scopes from authenticated server-side context.
var ErrInvalidScope = errors.New("eventbus: invalid scope")

// Scope identifies an isolated event channel. Every field is opaque to the bus;
// Key alone defines the isolation boundary.
type Scope struct {
	User   string `json:"user"`
	Domain string `json:"domain"`
	ID     string `json:"id,omitempty"`
	Epoch  string `json:"epoch,omitempty"`
}

// Key returns a stable, unambiguous room key. Each field is length-prefixed, so
// no combination of separators inside a field can collide with another scope.
func (s Scope) Key() string {
	var builder strings.Builder
	for _, field := range [...]string{s.User, s.Domain, s.ID, s.Epoch} {
		builder.WriteString(strconv.Itoa(len(field)))
		builder.WriteByte(':')
		builder.WriteString(field)
		builder.WriteByte('|')
	}
	return builder.String()
}

// Valid rejects scopes that cannot safely identify a channel. Control
// characters are excluded because keys and envelopes travel through JSON and
// header-like contexts; the length cap keeps per-room indexes bounded.
func (s Scope) Valid() bool {
	if s.User == "" || s.Domain == "" {
		return false
	}
	total := 0
	for _, field := range [...]string{s.User, s.Domain, s.ID, s.Epoch} {
		if !utf8.ValidString(field) {
			return false
		}
		for _, r := range field {
			if unicode.IsControl(r) {
				return false
			}
		}
		total += len(field)
	}
	return total <= maxScopeLength
}

// Envelope is the opaque unit published to a channel. Seq and Revision are only
// numbers with domain-defined meaning; the bus never branches on them.
type Envelope struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Scope    Scope           `json:"scope"`
	Seq      int64           `json:"seq"`
	Revision int64           `json:"revision,omitempty"`
	Payload  json.RawMessage `json:"payload,omitempty"`
}
