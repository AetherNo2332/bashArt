package eventbus

import (
	"errors"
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
		{name: "header wins", query: "4", header: "9", want: "9"},
		{name: "header wins even when smaller", query: "9", header: "4", want: "4"},
		{name: "query fallback", query: "7", header: "", want: "7"},
		{name: "invalid header", query: "7", header: "bad", wantErr: true},
		{name: "invalid query", query: "bad", header: "", wantErr: true},
		{name: "invalid header with valid query", query: "7", header: "-1", wantErr: true},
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

func TestMergeCursorInvalidNumbers(t *testing.T) {
	invalid := []string{"abc", "-1", "+1", "1.5", " 1", "1 ", "0x10", "9223372036854775808"}
	for _, raw := range invalid {
		if _, err := MergeCursor(raw, "", CursorMax); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("query %q under CursorMax: error = %v, want ErrInvalidCursor", raw, err)
		}
		if _, err := MergeCursor("", raw, CursorHeaderFirst); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("header %q under header-first: error = %v, want ErrInvalidCursor", raw, err)
		}
	}
	if _, err := MergeCursor("2", "bad", CursorMax); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("invalid header must fail CursorMax: %v", err)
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
