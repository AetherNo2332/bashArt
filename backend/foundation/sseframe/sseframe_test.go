package sseframe

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

func TestEncode_Layout(t *testing.T) {
	frame, err := Encode(Event{ID: "evt-1", Name: "task.updated", Data: []byte("line1\r\nline2"), Retry: 3 * time.Second})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	want := "id: evt-1\nevent: task.updated\nretry: 3000\ndata: line1\ndata: line2\n\n"
	if string(frame) != want {
		t.Fatalf("frame = %q, want %q", frame, want)
	}
}

func TestEncode_RejectsMalformedFrames(t *testing.T) {
	cases := []Event{
		{},
		{ID: "bad\nid"},
		{ID: "space id"},
		{Name: "bad name"},
		{Name: "ok", Retry: -time.Second},
	}
	for i, e := range cases {
		if _, err := Encode(e); !errors.Is(err, ErrInvalidFrame) {
			t.Errorf("case %d: err = %v", i, err)
		}
	}
}

func TestWrite_SinkErrorsSurface(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, Event{Name: "ping", Data: nil}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if !bytes.HasSuffix(buf.Bytes(), []byte("\n\n")) {
		t.Fatalf("frame not terminated: %q", buf.Bytes())
	}
	if err := Write(errWriter{}, Event{Name: "ping"}); err == nil {
		t.Fatal("sink error swallowed")
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestCursor_EnforcesMonotonicGapless(t *testing.T) {
	c := NewCursor(0)
	if got := c.Last(); got != 0 {
		t.Fatalf("fresh cursor = %d", got)
	}
	// First acceptance may start anywhere (resume from snapshot).
	if err := c.Accept(5); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if err := c.Accept(5); !errors.Is(err, ErrCursorRegression) {
		t.Fatalf("repeat: %v", err)
	}
	if err := c.Accept(4); !errors.Is(err, ErrCursorRegression) {
		t.Fatalf("backwards: %v", err)
	}
	if err := c.Accept(7); !errors.Is(err, ErrCursorGap) {
		t.Fatalf("gap: %v", err)
	}
	if err := c.Accept(6); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if err := c.Accept(0); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("zero: %v", err)
	}
	if c.Last() != 6 {
		t.Fatalf("last = %d", c.Last())
	}
}

func TestParseCursor(t *testing.T) {
	cases := map[string]int64{"": 0, "0": 0, "12": 12, "seq: 9": 9, " seq:42 ": 42}
	for raw, want := range cases {
		got, err := ParseCursor(raw)
		if err != nil || got != want {
			t.Fatalf("ParseCursor(%q) = %d, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"-1", "abc", "1.5", "seq:x"} {
		if _, err := ParseCursor(raw); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("ParseCursor(%q) accepted", raw)
		}
	}
}
