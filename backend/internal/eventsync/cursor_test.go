package eventsync

import (
	"testing"

	"yingce/backend/internal/eventbus/contract"
)

// 别名复用是硬约束：赋值能在编译期证明不是同构新类型。
var (
	_ contract.Envelope = Envelope{}
	_ contract.Cursor   = Cursor("")
)

func TestNormalizeCursor(t *testing.T) {
	tests := []struct {
		name string
		in   Cursor
		want Cursor
	}{
		{name: "empty", in: "", want: ""},
		{name: "seq", in: "42", want: "42"},
		{name: "seq and revision", in: "42:7", want: "42:7"},
		{name: "leading zeros canonicalized", in: "0042", want: "42"},
		{name: "invalid seq collapses", in: "abc", want: ""},
		{name: "negative seq collapses", in: "-1", want: ""},
		{name: "overflow seq collapses", in: "9223372036854775808", want: ""},
		{name: "invalid revision drops revision only", in: "42:bad", want: "42"},
		{name: "zero seq with revision", in: "0:5", want: "0:5"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := NormalizeCursor(test.in); got != test.want {
				t.Fatalf("NormalizeCursor(%q) = %q, want %q", test.in, got, test.want)
			}
		})
	}
}

func TestCompareCursorPrefersSeqThenRevision(t *testing.T) {
	tests := []struct {
		name string
		a, b Cursor
		want int
	}{
		{name: "seq older", a: "4", b: "9", want: -1},
		{name: "seq newer", a: "9", b: "4", want: 1},
		{name: "revision breaks tie", a: "9:1", b: "9:2", want: -1},
		{name: "revision equal", a: "9:2", b: "9:2", want: 0},
		{name: "missing revision is zero", a: "9", b: "9:1", want: -1},
		{name: "invalid collapses to zero", a: "bad", b: "0", want: 0},
		{name: "invalid older than one", a: "bad", b: "1", want: -1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := CompareCursor(test.a, test.b); got != test.want {
				t.Fatalf("CompareCursor(%q, %q) = %d, want %d", test.a, test.b, got, test.want)
			}
		})
	}
}

func TestMergeCursorMaxNeverRegresses(t *testing.T) {
	tests := []struct {
		name string
		a, b Cursor
		want Cursor
	}{
		{name: "both empty", a: "", b: "", want: ""},
		{name: "larger seq wins", a: "4", b: "9", want: "9"},
		{name: "larger revision wins", a: "9:1", b: "9:2", want: "9:2"},
		{name: "invalid loses", a: "bad", b: "3", want: "3"},
		{name: "invalid revision normalized", a: "1:bad", b: "1", want: "1"},
		{name: "raw input normalized", a: "004", b: "2", want: "4"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := MergeCursorMax(test.a, test.b); got != test.want {
				t.Fatalf("MergeCursorMax(%q, %q) = %q, want %q", test.a, test.b, got, test.want)
			}
		})
	}
}

func TestCursorFromEnvelope(t *testing.T) {
	tests := []struct {
		name string
		in   Envelope
		want Cursor
	}{
		{name: "seq and revision", in: Envelope{ID: "evt", Seq: 42, Revision: 7}, want: "42:7"},
		{name: "seq only", in: Envelope{ID: "evt", Seq: 42}, want: "42"},
		{name: "negative revision clamped", in: Envelope{Seq: 42, Revision: -1}, want: "42"},
		{name: "opaque id fallback", in: Envelope{ID: "evt-1"}, want: "evt-1"},
		{name: "unsafe id omitted", in: Envelope{ID: "bad id"}, want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := CursorFromEnvelope(test.in); got != test.want {
				t.Fatalf("CursorFromEnvelope(%+v) = %q, want %q", test.in, got, test.want)
			}
		})
	}
}
