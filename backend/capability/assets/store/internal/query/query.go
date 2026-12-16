// Package query holds the pure SQL-building helpers of the assets store:
// placeholder rebinding, timestamp codec and the chunk-parts codec.
package query

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/assets/api"
)

// Rebind converts portable `?` placeholders to Postgres `$n`. SQLite keeps `?`.
func Rebind(statement, dialect string) string {
	if dialect != "postgres" {
		return statement
	}
	var b strings.Builder
	b.Grow(len(statement) + 8)
	n := 1
	for i := 0; i < len(statement); i++ {
		if statement[i] != '?' {
			b.WriteByte(statement[i])
			continue
		}
		b.WriteByte('$')
		b.WriteString(strconv.Itoa(n))
		n++
	}
	return b.String()
}

// timestampLayout is RFC3339 with a fixed nine-digit fraction. The fraction is
// never trimmed, so the text sorts exactly like the instant: RFC3339Nano drops
// trailing zeros, and then "…09:00:00.5Z" sorts before "…09:00:00Z", which
// silently breaks every `expires_at > ?` / `next_attempt_at <= ?` comparison of
// this package inside the same second.
const timestampLayout = "2006-01-02T15:04:05.000000000Z07:00"

// Timestamp renders a time for a TEXT column: UTC, fixed width, sorted
// lexicographically (which is why every comparison in this package is a string
// comparison on this exact format).
func Timestamp(t time.Time) string { return t.UTC().Format(timestampLayout) }

// ParseTimestamp reads a TEXT timestamp. It accepts both the fixed-width form
// written by Timestamp and the variable-width RFC3339Nano rows of older data.
func ParseTimestamp(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

// partsDoc is the persisted session payload. It keeps the received byte count
// and the byte length of every received part, so a re-upload of one index can
// replace its previous length instead of keeping a stale total.
type partsDoc struct {
	Parts    []int32         `json:"parts"`
	Sizes    map[int32]int64 `json:"sizes,omitempty"`
	Received int64           `json:"received"`
}

// PartsJSON serialises the session parts, their byte lengths and the received
// byte count.
func PartsJSON(parts []int32, sizes map[int32]int64, received int64) (string, error) {
	doc := partsDoc{Parts: parts, Sizes: sizes, Received: received}
	if doc.Parts == nil {
		doc.Parts = []int32{}
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// DecodeParts reads both shapes: the object form written by PartsJSON and a
// bare array of indices (the column default and hand-written rows). An object
// written before per-part sizes existed decodes with nil sizes; callers treat
// that as "part lengths unknown".
func DecodeParts(raw string) ([]int32, map[int32]int64, int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil, 0, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var indices []int32
		if err := json.Unmarshal([]byte(trimmed), &indices); err != nil {
			return nil, nil, 0, fmt.Errorf("%w: parts_json is not an index array", api.ErrInvalidInput)
		}
		return indices, nil, 0, nil
	}
	var doc partsDoc
	if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
		return nil, nil, 0, fmt.Errorf("%w: parts_json is not a session document", api.ErrInvalidInput)
	}
	return doc.Parts, doc.Sizes, doc.Received, nil
}
