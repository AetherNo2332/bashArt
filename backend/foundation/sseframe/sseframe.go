// Package sseframe encodes Server-Sent Events and validates monotonic cursors.
// It owns byte layout only: no business semantics, no transport, no state.
package sseframe

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
)

// Event is one SSE frame.
type Event struct {
	ID    string
	Name  string
	Data  []byte
	Retry time.Duration
}

// ErrInvalidFrame is returned for frames a browser would mis-parse.
var ErrInvalidFrame = errors.New("sseframe: invalid frame")

// ErrCursorRegression is returned when a cursor moves backwards or repeats.
var ErrCursorRegression = errors.New("sseframe: cursor must advance")

// ErrCursorGap is returned when a sequence skips a value.
var ErrCursorGap = errors.New("sseframe: cursor gap")

// ErrInvalidCursor is returned for an unparsable cursor value.
var ErrInvalidCursor = errors.New("sseframe: invalid cursor")

// Encode renders the frame, ending with the blank line that commits it.
func Encode(e Event) ([]byte, error) {
	if err := validate(e); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if e.ID != "" {
		b.WriteString("id: ")
		b.WriteString(e.ID)
		b.WriteByte('\n')
	}
	if e.Name != "" {
		b.WriteString("event: ")
		b.WriteString(e.Name)
		b.WriteByte('\n')
	}
	if e.Retry > 0 {
		b.WriteString("retry: ")
		b.WriteString(strconv.FormatInt(e.Retry.Milliseconds(), 10))
		b.WriteByte('\n')
	}
	data := bytes.ReplaceAll(e.Data, []byte("\r\n"), []byte("\n"))
	for _, line := range bytes.Split(data, []byte("\n")) {
		b.WriteString("data: ")
		b.Write(line)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// Write encodes straight into a ResponseWriter-shaped sink.
func Write(w io.Writer, e Event) error {
	frame, err := Encode(e)
	if err != nil {
		return err
	}
	_, err = w.Write(frame)
	return err
}

func validate(e Event) error {
	if e.ID != "" && (strings.ContainsAny(e.ID, "\r\n\x00") || strings.Contains(e.ID, " ")) {
		return ErrInvalidFrame
	}
	if e.Name != "" {
		for _, r := range e.Name {
			if !(r == '-' || r == '_' || r == '.' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				return ErrInvalidFrame
			}
		}
	}
	if e.Name == "" && e.Data == nil && e.ID == "" && e.Retry == 0 {
		return ErrInvalidFrame
	}
	if e.Retry < 0 {
		return ErrInvalidFrame
	}
	return nil
}

// Cursor accepts strictly increasing, gapless sequence numbers.
type Cursor struct {
	last    int64
	started bool
}

// NewCursor resumes after the given sequence (0 means "from the start").
func NewCursor(after int64) *Cursor {
	return &Cursor{last: after, started: after > 0}
}

// Accept advances the cursor, reporting regression and gaps explicitly.
func (c *Cursor) Accept(seq int64) error {
	if seq <= 0 {
		return ErrInvalidCursor
	}
	if seq <= c.last {
		return ErrCursorRegression
	}
	if c.started && seq != c.last+1 {
		return ErrCursorGap
	}
	c.last = seq
	c.started = true
	return nil
}

// Last reports the last accepted sequence (0 before the first Accept).
func (c *Cursor) Last() int64 { return c.last }

// ParseCursor parses a Last-Event-ID header value ("" means first connect).
func ParseCursor(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	if strings.HasPrefix(raw, "seq:") {
		raw = strings.TrimSpace(strings.TrimPrefix(raw, "seq:"))
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, ErrInvalidCursor
	}
	return n, nil
}
