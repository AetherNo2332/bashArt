package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/eventbus/frame"
	"yingce/backend/internal/model"
)

type agentWakePortStub struct {
	subscribe func(string) (<-chan model.AgentWakeEvent, int64, <-chan struct{}, func())
	page      func(int64, string) ([]model.AgentWakeEvent, error)
}

func (stub agentWakePortStub) AgentWakeSubscription(scope string) (<-chan model.AgentWakeEvent, int64, <-chan struct{}, func()) {
	return stub.subscribe(scope)
}

func (stub agentWakePortStub) PiWakeEventsForWorker(after int64, scope string) ([]model.AgentWakeEvent, error) {
	return stub.page(after, scope)
}

func TestAgentWakePortRejectsInvalidCursorBeforeSubscription(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/events", agentWakeStream(nil))
	for _, cursor := range []string{"-1", "invalid", "9223372036854775808"} {
		for _, header := range []bool{false, true} {
			path := "/events?after=" + cursor
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if header {
				req = httptest.NewRequest(http.MethodGet, "/events?after=0", nil)
				req.Header.Set("Last-Event-ID", cursor)
			}
			result := httptest.NewRecorder()
			router.ServeHTTP(result, req)
			if result.Code != http.StatusBadRequest || result.Body.Len() != 0 || result.Header().Get("Content-Type") == "text/event-stream" {
				t.Fatalf("invalid cursor %q header=%v: %d %s", cursor, header, result.Code, result.Body)
			}
		}
	}
}

func TestAgentWakePortCursorPrecedenceAndWorkerScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		path   string
		header string
		after  int64
	}{
		{path: "/events", after: 0},
		{path: "/events?after=11", after: 11},
		{path: "/events?after=invalid", header: "7", after: 7},
	} {
		t.Run(test.path+test.header, func(t *testing.T) {
			subscriptions, pages := 0, 0
			wake := agentWakePortStub{
				subscribe: func(scope string) (<-chan model.AgentWakeEvent, int64, <-chan struct{}, func()) {
					subscriptions++
					if scope != "worker-owner" {
						t.Fatalf("subscription scope: %q", scope)
					}
					return nil, 0, nil, nil
				},
				page: func(after int64, scope string) ([]model.AgentWakeEvent, error) {
					pages++
					if after != test.after || scope != "worker-owner" {
						t.Fatalf("page after=%d scope=%q", after, scope)
					}
					return nil, errors.New("wake read denied")
				},
			}
			router := gin.New()
			router.GET("/events", func(c *gin.Context) { c.Set("agentWorkerUserID", "worker-owner") }, agentWakeStream(wake))
			path := test.path + "&userId=foreign"
			if !strings.Contains(test.path, "?") {
				path = test.path + "?userId=foreign"
			}
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Last-Event-ID", test.header)
			result := httptest.NewRecorder()
			router.ServeHTTP(result, req)
			if result.Code != http.StatusOK || result.Body.Len() != 0 || subscriptions != 1 || pages != 1 {
				t.Fatalf("read failure changed: %d %s subscriptions=%d pages=%d", result.Code, result.Body, subscriptions, pages)
			}
			if result.Header().Get("Content-Type") != "text/event-stream" || result.Header().Get("Cache-Control") != "no-cache" || result.Header().Get("X-Accel-Buffering") != "no" {
				t.Fatalf("SSE headers: %v", result.Header())
			}
		})
	}
}

func TestAgentWakePortReadBoundaryAndFailurePreserveCursor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	result := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(result)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/events", nil)
	readErr := errors.New("wake read failed")
	wake := agentWakePortStub{page: func(after int64, scope string) ([]model.AgentWakeEvent, error) {
		if after != 3 || scope != "owner" {
			t.Fatalf("page after=%d scope=%q", after, scope)
		}
		return []model.AgentWakeEvent{{Sequence: 4, UserID: "owner", Kind: "visible"}, {Sequence: 6, Kind: "future"}}, nil
	}}
	stream := agentWakeSSE{ctx: ctx, svc: wake, after: 3, scope: "owner", writer: frame.NewSSEWriter(ctx.Writer)}
	full, err := stream.page(4)
	if err != nil || full || stream.after != 4 || !strings.Contains(result.Body.String(), "id: 4\n") || strings.Contains(result.Body.String(), "future") || strings.Contains(result.Body.String(), "owner") {
		t.Fatalf("boundary page: full=%v err=%v after=%d body=%s", full, err, stream.after, result.Body)
	}
	wake.page = func(after int64, scope string) ([]model.AgentWakeEvent, error) {
		return nil, readErr
	}
	stream.svc = wake
	before := result.Body.String()
	if full, err := stream.page(9); full || !errors.Is(err, readErr) || stream.after != 4 || result.Body.String() != before {
		t.Fatalf("failed page changed stream: full=%v err=%v after=%d body=%s", full, err, stream.after, result.Body)
	}
}

func TestAgentWakePortLiveDeduplicatesAndUnsubscribes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	events := make(chan model.AgentWakeEvent, 3)
	events <- model.AgentWakeEvent{Sequence: 4, Kind: "replayed"}
	events <- model.AgentWakeEvent{Sequence: 5, Kind: "next"}
	events <- model.AgentWakeEvent{Sequence: 5, Kind: "duplicate"}
	close(events)
	subscriptions, unsubscribed := 0, 0
	wake := agentWakePortStub{
		subscribe: func(scope string) (<-chan model.AgentWakeEvent, int64, <-chan struct{}, func()) {
			subscriptions++
			if subscriptions == 1 {
				return events, 4, nil, func() { unsubscribed++ }
			}
			return nil, 0, nil, nil
		},
		page: func(after int64, scope string) ([]model.AgentWakeEvent, error) {
			if after != 5 || scope != "owner" {
				t.Fatalf("reconnect after=%d scope=%q", after, scope)
			}
			return nil, errors.New("poll stopped")
		},
	}
	router := gin.New()
	router.GET("/events", func(c *gin.Context) { c.Set("agentWorkerUserID", "owner") }, agentWakeStream(wake))
	result := httptest.NewRecorder()
	router.ServeHTTP(result, httptest.NewRequest(http.MethodGet, "/events?after=4", nil))
	if subscriptions != 2 || unsubscribed != 1 || strings.Count(result.Body.String(), "id: 5\n") != 1 || strings.Contains(result.Body.String(), "replayed") || strings.Contains(result.Body.String(), "duplicate") {
		t.Fatalf("live replay: subscriptions=%d unsubscribed=%d body=%s", subscriptions, unsubscribed, result.Body)
	}
}

type agentWakeFailedWriter struct {
	header http.Header
	err    error
}

func (writer *agentWakeFailedWriter) Header() http.Header { return writer.header }
func (writer *agentWakeFailedWriter) WriteHeader(int)     {}
func (writer *agentWakeFailedWriter) Flush()              {}
func (writer *agentWakeFailedWriter) Write([]byte) (int, error) {
	return 0, writer.err
}

func TestAgentWakePortFailedWriteKeepsCursorAndHeartbeatFormat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	writeErr := errors.New("client disconnected")
	writer := &agentWakeFailedWriter{header: make(http.Header), err: writeErr}
	ctx, _ := gin.CreateTestContext(writer)
	stream := agentWakeSSE{ctx: ctx, after: 3, writer: frame.NewSSEWriter(ctx.Writer)}
	if err := stream.write(model.AgentWakeEvent{Sequence: 8}); !errors.Is(err, writeErr) || stream.after != 3 {
		t.Fatalf("failed event advanced cursor: err=%v after=%d", err, stream.after)
	}
	if err := stream.sendHeartbeat(); !errors.Is(err, writeErr) || stream.after != 3 {
		t.Fatalf("heartbeat write failure: err=%v after=%d", err, stream.after)
	}
	result := httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(result)
	stream.ctx, stream.writer = ctx, frame.NewSSEWriter(ctx.Writer)
	if err := stream.sendHeartbeat(); err != nil || result.Body.String() != ": heartbeat\n\n" || stream.after != 3 || !result.Flushed {
		t.Fatalf("heartbeat changed cursor or frame: err=%v after=%d body=%q", err, stream.after, result.Body.String())
	}
}

func TestAgentWakePortLiveReadFailureUnsubscribes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	unsubscribed := 0
	wake := agentWakePortStub{
		subscribe: func(string) (<-chan model.AgentWakeEvent, int64, <-chan struct{}, func()) {
			return make(chan model.AgentWakeEvent), 10, nil, func() { unsubscribed++ }
		},
		page: func(int64, string) ([]model.AgentWakeEvent, error) {
			return nil, errors.New("backfill failed")
		},
	}
	router := gin.New()
	router.GET("/events", agentWakeStream(wake))
	result := httptest.NewRecorder()
	router.ServeHTTP(result, httptest.NewRequest(http.MethodGet, "/events", nil))
	if unsubscribed != 1 || result.Body.Len() != 0 {
		t.Fatalf("backfill failure leaked subscription: unsubscribed=%d body=%s", unsubscribed, result.Body)
	}
}
