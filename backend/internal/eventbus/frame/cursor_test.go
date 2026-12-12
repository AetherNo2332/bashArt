package frame

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadMaxNumericCursorKeepsLargerCandidate(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/events?after=7", nil)
	request.Header.Set("Last-Event-ID", "3")
	after, err := ReadMaxNumericCursor(request)
	if err != nil || after != 7 {
		t.Fatalf("cursor = %d, err = %v; want 7", after, err)
	}

	request = httptest.NewRequest(http.MethodGet, "/events", nil)
	request.Header.Set("Last-Event-ID", "3")
	if after, err = ReadMaxNumericCursor(request); err != nil || after != 3 {
		t.Fatalf("header-only cursor = %d, err = %v; want 3", after, err)
	}

	if after, err = ReadMaxNumericCursor(httptest.NewRequest(http.MethodGet, "/events", nil)); err != nil || after != 0 {
		t.Fatalf("omitted cursor = %d, err = %v; want 0", after, err)
	}
}

func TestReadNumericCursorRejectsInvalidCandidates(t *testing.T) {
	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/events?after=abc", nil),
		httptest.NewRequest(http.MethodGet, "/events?after=-1", nil),
	} {
		if after, err := ReadMaxNumericCursor(request); !errors.Is(err, ErrNumericCursorRequired) || after != 0 {
			t.Fatalf("query cursor %q = %d, err = %v; want rejection", request.URL.RawQuery, after, err)
		}
	}
	request := httptest.NewRequest(http.MethodGet, "/events?after=5", nil)
	request.Header.Set("Last-Event-ID", "invalid")
	if after, err := ReadMaxNumericCursor(request); !errors.Is(err, ErrNumericCursorRequired) || after != 0 {
		t.Fatalf("invalid header = %d, err = %v; want rejection", after, err)
	}
}

func TestReadHeaderFirstNumericCursorTrustsHeader(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/events?after=9", nil)
	request.Header.Set("Last-Event-ID", "5")
	if after, err := ReadHeaderFirstNumericCursor(request); err != nil || after != 5 {
		t.Fatalf("header-first cursor = %d, err = %v; want 5", after, err)
	}

	request = httptest.NewRequest(http.MethodGet, "/events?after=9", nil)
	if after, err := ReadHeaderFirstNumericCursor(request); err != nil || after != 9 {
		t.Fatalf("query fallback cursor = %d, err = %v; want 9", after, err)
	}

	if after, err := ReadHeaderFirstNumericCursor(httptest.NewRequest(http.MethodGet, "/events", nil)); err != nil || after != 0 {
		t.Fatalf("omitted cursor = %d, err = %v; want 0", after, err)
	}
}

func TestReadHeaderFirstNumericCursorRejectsInvalidFallback(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/events?after=invalid", nil)
	if after, err := ReadHeaderFirstNumericCursor(request); !errors.Is(err, ErrNumericCursorRequired) || after != 0 {
		t.Fatalf("invalid fallback = %d, err = %v; want rejection", after, err)
	}
	request = httptest.NewRequest(http.MethodGet, "/events?after=0", nil)
	request.Header.Set("Last-Event-ID", "-1")
	if after, err := ReadHeaderFirstNumericCursor(request); !errors.Is(err, ErrNumericCursorRequired) || after != 0 {
		t.Fatalf("invalid header = %d, err = %v; want rejection", after, err)
	}
}

func TestNumericCursorOmitsNonPositiveSequence(t *testing.T) {
	if got := NumericCursor(0); got != "" {
		t.Fatalf("zero sequence = %q, want empty", got)
	}
	if got := NumericCursor(-2); got != "" {
		t.Fatalf("negative sequence = %q, want empty", got)
	}
	if got := NumericCursor(42); got != "42" {
		t.Fatalf("positive sequence = %q, want 42", got)
	}
}

func TestSequenceCursorAlwaysRenders(t *testing.T) {
	if got := SequenceCursor(0); got != "0" {
		t.Fatalf("zero sequence = %q, want 0", got)
	}
	if got := SequenceCursor(7); got != "7" {
		t.Fatalf("sequence = %q, want 7", got)
	}
}

func TestWriteJSONSequenceOmitsZeroIDAndKeepsEventLine(t *testing.T) {
	recorder := httptest.NewRecorder()
	writer := NewSSEWriter(recorder)
	if err := writer.WriteJSONSequence(0, "run_snapshot", map[string]bool{"ok": true}); err != nil {
		t.Fatalf("WriteJSONSequence: %v", err)
	}
	if got := recorder.Body.String(); got != "event: run_snapshot\ndata: {\"ok\":true}\n\n" {
		t.Fatalf("frame = %q", got)
	}
	if !recorder.Flushed {
		t.Fatal("frame must flush")
	}
}

func TestWriteJSONKeepsRequiredIDWithoutEventLine(t *testing.T) {
	recorder := httptest.NewRecorder()
	writer := NewSSEWriter(recorder)
	if err := writer.WriteJSON(SequenceCursor(0), "", map[string]string{"kind": "wake"}); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	if got := recorder.Body.String(); got != "id: 0\ndata: {\"kind\":\"wake\"}\n\n" {
		t.Fatalf("wake frame = %q", got)
	}
}
