package correlation

import (
	"context"
	"strings"
	"testing"
)

func TestWithRequestAndIDsFrom(t *testing.T) {
	ctx := WithRequest(context.Background(), IDs{RequestID: "req-1", TraceID: "trace-1"})
	got := IDsFrom(ctx)
	if got.RequestID != "req-1" || got.TraceID != "trace-1" {
		t.Fatalf("IDsFrom = %+v", got)
	}
}

func TestIDsFromMissing(t *testing.T) {
	if got := IDsFrom(context.Background()); !got.Missing() {
		t.Fatalf("expected missing, got %+v", got)
	}
	var nilCtx context.Context
	if got := IDsFrom(nilCtx); !got.Missing() {
		t.Fatalf("expected missing for nil ctx, got %+v", got)
	}
}

func TestWithRequestKeepsExistingValues(t *testing.T) {
	ctx := WithRequest(context.Background(), IDs{RequestID: "req-1", TraceID: "trace-1"})
	ctx = WithRequest(ctx, IDs{RequestID: "req-2"})
	got := IDsFrom(ctx)
	if got.RequestID != "req-2" || got.TraceID != "trace-1" {
		t.Fatalf("IDsFrom = %+v", got)
	}
}

func TestNewIDsAreValid(t *testing.T) {
	for _, id := range []string{NewRequestID(), NewTraceID()} {
		if NormalizeTraceID(id) != id {
			t.Fatalf("generated id %q is not valid", id)
		}
		if len(id) > MaxIDLength {
			t.Fatalf("generated id %q exceeds max length", id)
		}
	}
}

func TestNormalizeTraceIDRejectsUnsafeInput(t *testing.T) {
	cases := []string{"", " ", "has space", "semi;colon", strings.Repeat("a", MaxIDLength+1), "中文"}
	for _, raw := range cases {
		if got := NormalizeTraceID(raw); got != "" {
			t.Fatalf("NormalizeTraceID(%q) = %q, want empty", raw, got)
		}
	}
	if got := NormalizeTraceID("  trace-ok.1:A_b-2  "); got != "trace-ok.1:A_b-2" {
		t.Fatalf("NormalizeTraceID trimmed = %q", got)
	}
}
