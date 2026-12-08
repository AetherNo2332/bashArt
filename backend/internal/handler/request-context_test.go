package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/correlation"

	"github.com/gin-gonic/gin"
)

func TestRequestCorrelationMiddlewarePopulatesContextBeforeBusinessHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestCorrelationMiddleware())
	var (
		ctxIDs      correlation.IDs
		headerID    string
		headerTrace string
		helperID    string
		helperTrace string
	)
	router.GET("/probe", func(c *gin.Context) {
		ctxIDs = correlation.IDsFrom(c.Request.Context())
		headerID = c.Writer.Header().Get(requestIDHeader)
		headerTrace = c.Writer.Header().Get(traceIDHeader)
		helperID = RequestID(c)
		helperTrace = TraceID(c)
		c.Status(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/probe", nil)
	request.Header.Set(requestIDHeader, "client-supplied-request")
	request.Header.Set(traceIDHeader, "trace-client-1")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if ctxIDs.RequestID == "" || ctxIDs.TraceID == "" {
		t.Fatalf("request context not populated before handler: %+v", ctxIDs)
	}
	if ctxIDs.RequestID == "client-supplied-request" {
		t.Fatal("client-supplied request ID was accepted")
	}
	if ctxIDs.TraceID != "trace-client-1" {
		t.Fatalf("valid client trace ID not preserved: %+v", ctxIDs)
	}
	if headerID != ctxIDs.RequestID || headerTrace != ctxIDs.TraceID {
		t.Fatalf("response headers = %q/%q, context = %+v", headerID, headerTrace, ctxIDs)
	}
	if helperID != ctxIDs.RequestID || helperTrace != ctxIDs.TraceID {
		t.Fatalf("helper IDs = %q/%q, context = %+v", helperID, helperTrace, ctxIDs)
	}
}

func TestRequestCorrelationMiddlewareReplacesInvalidTraceHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestCorrelationMiddleware())
	var ids correlation.IDs
	router.GET("/probe", func(c *gin.Context) {
		ids = correlation.IDsFrom(c.Request.Context())
		c.Status(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/probe", nil)
	request.Header.Set(traceIDHeader, "trace with spaces;injection")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if ids.TraceID == "" || ids.TraceID == "trace with spaces;injection" {
		t.Fatalf("invalid trace header not replaced: %+v", ids)
	}
	if got := recorder.Header().Get(traceIDHeader); got != ids.TraceID {
		t.Fatalf("response trace = %q, context = %q", got, ids.TraceID)
	}
}

func TestRequestCorrelationMiddlewareGeneratesRequestIDWithoutClientHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestCorrelationMiddleware())
	var ids correlation.IDs
	router.GET("/probe", func(c *gin.Context) {
		ids = correlation.IDsFrom(c.Request.Context())
		c.Status(http.StatusNoContent)
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/probe", nil))

	if ids.RequestID == "" || ids.TraceID == "" || ids.Missing() {
		t.Fatalf("generated IDs missing: %+v", ids)
	}
}
