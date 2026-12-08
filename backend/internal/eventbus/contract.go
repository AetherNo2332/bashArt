package eventbus

import (
	"errors"
	"strconv"
)

// Cursor is opaque to the transport. Only helpers that explicitly declare a
// numeric cursor contract interpolate it as an integer.
type Cursor string

// Empty reports whether the cursor was omitted.
func (c Cursor) Empty() bool {
	return c == ""
}

// CursorMergePolicy selects how ?after= and Last-Event-ID are combined. The
// policy is explicit per endpoint because the two existing producers disagree:
// task text streams take the maximum while internal agent streams trust the
// header.
type CursorMergePolicy uint8

const (
	// CursorMax parses both candidates as non-negative integers and keeps the
	// larger one, so a reconnect never moves backwards.
	CursorMax CursorMergePolicy = iota
	// CursorHeaderFirst trusts Last-Event-ID and falls back to ?after= only when
	// the header is absent.
	CursorHeaderFirst
)

var (
	ErrInvalidCursor       = errors.New("eventbus: invalid cursor")
	ErrInvalidCursorPolicy = errors.New("eventbus: invalid cursor merge policy")
)

// MergeCursor combines ?after= and Last-Event-ID under an explicit policy. It
// never silently swallows an invalid candidate: either the merged cursor is
// valid or the caller gets an error.
func MergeCursor(query, header string, policy CursorMergePolicy) (Cursor, error) {
	switch policy {
	case CursorMax:
		if query == "" && header == "" {
			return "", nil
		}
		var largest int64
		for _, raw := range [...]string{query, header} {
			if raw == "" {
				continue
			}
			value, ok := parseCursorNumber(raw)
			if !ok {
				return "", ErrInvalidCursor
			}
			if value > largest {
				largest = value
			}
		}
		return Cursor(strconv.FormatInt(largest, 10)), nil
	case CursorHeaderFirst:
		raw := header
		if raw == "" {
			raw = query
		}
		if raw == "" {
			return "", nil
		}
		// Header-first endpoints may emit opaque cursors (for example an
		// envelope ID when Seq is zero). Validate the token for frame/header
		// safety but do not force it into the numeric comparison contract.
		if !validOpaqueCursor(raw) {
			return "", ErrInvalidCursor
		}
		return Cursor(raw), nil
	default:
		return "", ErrInvalidCursorPolicy
	}
}

// CursorForEnvelope emits the id field used by SSE and the WS replay hint.
// Numeric sequences win when present; otherwise the envelope ID is used only
// when it is a safe opaque token. Unsafe IDs must not be emitted into SSE
// id:/Last-Event-ID fields.
func CursorForEnvelope(env Envelope) Cursor {
	if env.Seq > 0 {
		return Cursor(strconv.FormatInt(env.Seq, 10))
	}
	if validOpaqueCursor(env.ID) {
		return Cursor(env.ID)
	}
	return ""
}

const maxCursorTokenLength = 512

// validOpaqueCursor accepts the token alphabet that is safe both as an SSE id
// line and as a Last-Event-ID header value. Non-ASCII, whitespace, controls,
// quotes, separators, and overlong values are rejected.
func validOpaqueCursor(raw string) bool {
	if raw == "" || len(raw) > maxCursorTokenLength {
		return false
	}
	for i := 0; i < len(raw); i++ {
		character := raw[i]
		switch {
		case character >= 'a' && character <= 'z',
			character >= 'A' && character <= 'Z',
			character >= '0' && character <= '9',
			character == '-', character == '_', character == '.',
			character == ':', character == '~':
		default:
			return false
		}
	}
	return true
}

// parseCursorNumber accepts only plain decimal digits. strconv.ParseInt alone
// would also accept a leading '+' and surrounding whitespace, which are not
// part of the wire contract for these cursors.
func parseCursorNumber(raw string) (int64, bool) {
	if raw == "" {
		return 0, false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 {
		return 0, false
	}
	return value, true
}
