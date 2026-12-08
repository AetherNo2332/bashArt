package eventbus

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMergeCursorMax(t *testing.T) {
	tests := []struct {
		name   string
		query  string
		header string
		want   Cursor
	}{
		{name: "both empty", query: "", header: "", want: ""},
		{name: "query only", query: "4", header: "", want: "4"},
		{name: "header only", query: "", header: "9", want: "9"},
		{name: "header larger", query: "4", header: "9", want: "9"},
		{name: "query larger", query: "9", header: "4", want: "9"},
		{name: "equal", query: "5", header: "5", want: "5"},
		{name: "zero", query: "0", header: "", want: "0"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := MergeCursor(test.query, test.header, CursorMax)
			if err != nil {
				t.Fatalf("MergeCursor: %v", err)
			}
			if got != test.want {
				t.Fatalf("cursor = %q, want %q", got, test.want)
			}
		})
	}
}

func TestMergeCursorHeaderFirst(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		header  string
		want    Cursor
		wantErr bool
	}{
		{name: "both empty", query: "", header: "", want: ""},
		{name: "header wins opaque", query: "4", header: "evt-9", want: "evt-9"},
		{name: "header wins even when numeric smaller", query: "9", header: "4", want: "4"},
		{name: "query fallback", query: "evt-query", header: "", want: "evt-query"},
		{name: "numeric token is opaque too", query: "", header: "007", want: "007"},
		{name: "safe alphabet", query: "", header: "AZaz09-_.:~", want: "AZaz09-_.:~"},
		{name: "invalid header newline", query: "7", header: "bad\n", wantErr: true},
		{name: "invalid query nul", query: "bad\x00", header: "", wantErr: true},
		{name: "invalid header with valid query", query: "7", header: "bad\x00", wantErr: true},
		{name: "invalid space", query: "", header: "bad token", wantErr: true},
		{name: "invalid non-ascii", query: "", header: "游标", wantErr: true},
		{name: "invalid plus", query: "", header: "evt+1", wantErr: true},
		{name: "overlong", query: "", header: strings.Repeat("a", maxCursorTokenLength+1), wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := MergeCursor(test.query, test.header, CursorHeaderFirst)
			if test.wantErr {
				if !errors.Is(err, ErrInvalidCursor) {
					t.Fatalf("error = %v, want ErrInvalidCursor", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("MergeCursor: %v", err)
			}
			if got != test.want {
				t.Fatalf("cursor = %q, want %q", got, test.want)
			}
		})
	}
}

func TestMergeCursorMaxRejectsNonNumeric(t *testing.T) {
	invalid := []string{"abc", "-1", "+1", "1.5", " 1", "1 ", "0x10", "9223372036854775808", "evt-uuid"}
	for _, raw := range invalid {
		if _, err := MergeCursor(raw, "", CursorMax); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("query %q under CursorMax: error = %v, want ErrInvalidCursor", raw, err)
		}
		if _, err := MergeCursor("", raw, CursorMax); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("header %q under CursorMax: error = %v, want ErrInvalidCursor", raw, err)
		}
	}
	if _, err := MergeCursor("2", "bad\n", CursorMax); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("invalid header must fail CursorMax: %v", err)
	}
}

func TestMergeCursorHeaderFirstRejectsUnsafeTokens(t *testing.T) {
	unsafe := []string{
		"bad\n", "bad\r", "bad\x00", "bad\t", "bad token", "bad/segment",
		"bad\\segment", `bad"quote`, "bad+plus", "bad%percent", "游标",
		strings.Repeat("a", maxCursorTokenLength+1),
	}
	for _, raw := range unsafe {
		if _, err := MergeCursor("", raw, CursorHeaderFirst); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("header %q under header-first: error = %v, want ErrInvalidCursor", raw, err)
		}
		if _, err := MergeCursor(raw, "", CursorHeaderFirst); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("query %q under header-first: error = %v, want ErrInvalidCursor", raw, err)
		}
	}
}

func TestMergeCursorUnknownPolicy(t *testing.T) {
	if _, err := MergeCursor("1", "2", CursorMergePolicy(99)); !errors.Is(err, ErrInvalidCursorPolicy) {
		t.Fatalf("error = %v, want ErrInvalidCursorPolicy", err)
	}
	if _, err := MergeCursor("", "", CursorMergePolicy(99)); !errors.Is(err, ErrInvalidCursorPolicy) {
		t.Fatalf("unknown policy must fail even with empty cursors: %v", err)
	}
}

// TestMergeCursorPolicyDivergence pins the reconnect-order case that made the
// policy explicit: when the header lags behind the query, max keeps the query
// while header-first trusts the header. (When the header is ahead, both chosen
// policies intentionally agree.)
func TestMergeCursorPolicyDivergence(t *testing.T) {
	maxCursor, err := MergeCursor("9", "4", CursorMax)
	if err != nil {
		t.Fatalf("CursorMax: %v", err)
	}
	headerCursor, err := MergeCursor("9", "4", CursorHeaderFirst)
	if err != nil {
		t.Fatalf("CursorHeaderFirst: %v", err)
	}
	if maxCursor != "9" || headerCursor != "4" {
		t.Fatalf("policies did not diverge: max=%q header-first=%q", maxCursor, headerCursor)
	}

	aheadHeader, err := MergeCursor("4", "9", CursorMax)
	if err != nil {
		t.Fatalf("CursorMax: %v", err)
	}
	aheadHeaderFirst, err := MergeCursor("4", "9", CursorHeaderFirst)
	if err != nil {
		t.Fatalf("CursorHeaderFirst: %v", err)
	}
	if aheadHeader != "9" || aheadHeaderFirst != "9" {
		t.Fatalf("header-ahead case should agree: max=%q header-first=%q", aheadHeader, aheadHeaderFirst)
	}
}

func TestCursorOpaqueRoundTrip(t *testing.T) {
	for _, id := range []string{"evt-uuid", "AZaz09-_.:~", "007"} {
		cursor := CursorForEnvelope(Envelope{ID: id})
		if cursor != Cursor(id) {
			t.Fatalf("emitted cursor = %q, want %q", cursor, id)
		}
		merged, err := MergeCursor("", string(cursor), CursorHeaderFirst)
		if err != nil {
			t.Fatalf("header-first rejected emitted cursor %q: %v", cursor, err)
		}
		if merged != cursor {
			t.Fatalf("round trip changed cursor: got %q, want %q", merged, cursor)
		}

		request := httptest.NewRequest(http.MethodGet, "/stream", nil)
		request.Header.Set("Last-Event-ID", string(cursor))
		parsed, err := ParseCursor(request, CursorHeaderFirst)
		if err != nil {
			t.Fatalf("ParseCursor rejected emitted cursor %q: %v", cursor, err)
		}
		if parsed != cursor {
			t.Fatalf("ParseCursor changed cursor: got %q, want %q", parsed, cursor)
		}
	}
}

func TestCursorForEnvelopeUnsafeIDIsOmitted(t *testing.T) {
	unsafe := []string{
		"bad\nid", "bad\rid", "bad\x00id", "bad\tid", "bad id", "bad/id",
		"bad\\id", `bad"id`, "bad+id", "bad%id", "游标",
		strings.Repeat("a", maxCursorTokenLength+1),
	}
	for _, id := range unsafe {
		if got := CursorForEnvelope(Envelope{ID: id}); got != "" {
			t.Fatalf("unsafe id %q emitted cursor %q", id, got)
		}
	}
	if got := CursorForEnvelope(Envelope{ID: "bad\nid", Seq: 5}); got != "5" {
		t.Fatalf("numeric sequence should win for unsafe id: %q", got)
	}
	if got := CursorForEnvelope(Envelope{ID: ""}); got != "" {
		t.Fatalf("empty id emitted cursor %q", got)
	}
}

func TestCursorForEnvelope(t *testing.T) {
	if got := CursorForEnvelope(Envelope{ID: "id-1", Seq: 42}); got != "42" {
		t.Fatalf("seq cursor = %q, want 42", got)
	}
	if got := CursorForEnvelope(Envelope{ID: "id-1", Seq: 0}); got != "id-1" {
		t.Fatalf("id cursor = %q, want id-1", got)
	}
	if got := CursorForEnvelope(Envelope{}); got != "" {
		t.Fatalf("empty cursor = %q, want empty", got)
	}
	if !Cursor("").Empty() || Cursor("1").Empty() {
		t.Fatal("Cursor.Empty is wrong")
	}
}
