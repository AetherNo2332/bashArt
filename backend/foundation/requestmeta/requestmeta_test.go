package requestmeta

import (
	"context"
	"strings"
	"testing"
)

func TestFrom_MissingBindingReturnsEmpty(t *testing.T) {
	req, trace := From(context.Background())
	if req != "" || trace != "" {
		t.Fatalf("From(background) = %q/%q, want empty", req, trace)
	}
}

func TestWith_RoundTripsBothIDs(t *testing.T) {
	ctx := Bind(context.Background(), "req-1", "trace-1")
	req, trace := From(ctx)
	if req != "req-1" || trace != "trace-1" {
		t.Fatalf("From = %q/%q, want req-1/trace-1", req, trace)
	}
}

func TestClean_AcceptsLegalCharsAndTrimsSpace(t *testing.T) {
	cases := map[string]string{
		"req-1":          "req-1",
		"  trace_abc-7 ": "trace_abc-7",
		"ABC_012-xyz":    "ABC_012-xyz",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClean_RejectsInvalidOrOversized(t *testing.T) {
	for _, in := range []string{
		"",
		"   ",
		"req/1",
		"req.1",
		"req$1",
		"req 1",
		"req#1",
		strings.Repeat("a", maxIDLength+1),
	} {
		if got := Clean(in); got != "" {
			t.Errorf("Clean(%q) = %q, want empty", in, got)
		}
	}
	if got := Clean(strings.Repeat("a", maxIDLength)); len(got) != maxIDLength {
		t.Fatalf("Clean(128 chars) len = %d, want 128", len(got))
	}
}

func TestMint_ProducesUnique32HexIDs(t *testing.T) {
	a, err := Mint(nil)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	b, err := Mint(nil)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if len(a) != 32 || len(b) != 32 || a == b {
		t.Fatalf("Mint pair = %q, %q; want two distinct 32-hex ids", a, b)
	}
	for _, c := range a + b {
		if !strings.ContainsRune("0123456789abcdef", c) {
			t.Fatalf("Mint id contains non-hex rune %q", c)
		}
	}
}
