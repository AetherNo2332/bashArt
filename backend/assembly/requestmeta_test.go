package assembly_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/assembly"
	"bashart/backend/foundation/requestmeta"
)

func TestRequestMetaHandler_MintsWhenHeadersAbsent(t *testing.T) {
	var gotCtx interface{}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCtx = r.Context()
		w.WriteHeader(http.StatusOK)
	})
	h := assembly.RequestMetaHandler(next, func() (string, error) { return "req-mint-1", nil })

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := rec.Header().Get(requestmeta.RequestIDHeader); got != "req-mint-1" {
		t.Fatalf("response %s = %q, want req-mint-1", requestmeta.RequestIDHeader, got)
	}
	if got := rec.Header().Get(requestmeta.TraceIDHeader); got != "req-mint-1" {
		t.Fatalf("response %s = %q, want req-mint-1", requestmeta.TraceIDHeader, got)
	}
	req, trace := requestmeta.From(gotCtx.(context.Context))
	if req != "req-mint-1" || trace != "req-mint-1" {
		t.Fatalf("context ids = %q/%q, want req-mint-1/req-mint-1", req, trace)
	}
}

func TestRequestMetaHandler_PassesThroughCleanedInboundIDs(t *testing.T) {
	var gotCtx interface{}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCtx = r.Context()
	})
	h := assembly.RequestMetaHandler(next, func() (string, error) { return "req-mint-1", nil })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(requestmeta.RequestIDHeader, "  in-req-1 ")
	req.Header.Set(requestmeta.TraceIDHeader, "in-trace-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if got := rec.Header().Get(requestmeta.RequestIDHeader); got != "in-req-1" {
		t.Fatalf("request id = %q, want in-req-1", got)
	}
	if got := rec.Header().Get(requestmeta.TraceIDHeader); got != "in-trace-1" {
		t.Fatalf("trace id = %q, want in-trace-1", got)
	}
	rid, tid := requestmeta.From(gotCtx.(context.Context))
	if rid != "in-req-1" || tid != "in-trace-1" {
		t.Fatalf("context ids = %q/%q, want in-req-1/in-trace-1", rid, tid)
	}
}

func TestRequestMetaHandler_InvalidInboundIDIsMinted(t *testing.T) {
	var gotCtx interface{}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCtx = r.Context()
	})
	h := assembly.RequestMetaHandler(next, func() (string, error) { return "req-mint-1", nil })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(requestmeta.RequestIDHeader, "req/1") // illegal character
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	rid, tid := requestmeta.From(gotCtx.(context.Context))
	if rid != "req-mint-1" {
		t.Fatalf("request id = %q, want minted req-mint-1", rid)
	}
	if tid != "req-mint-1" {
		t.Fatalf("trace id = %q, want fallback req-mint-1", tid)
	}
}

func TestRequestMetaHandler_FallbackMintWhenGeneratorNil(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	h := assembly.RequestMetaHandler(next, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	rid := rec.Header().Get(requestmeta.RequestIDHeader)
	if len(rid) != 32 || !isHex(rid) {
		t.Fatalf("fallback request id = %q, want 32-hex", rid)
	}
}

func isHex(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}
