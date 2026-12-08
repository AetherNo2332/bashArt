package eventbus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWriteSSEAllFields(t *testing.T) {
	var buffer bytes.Buffer
	err := WriteSSE(&buffer, SSEFrame{
		ID:    "42",
		Event: "delta",
		Data:  []byte("line one\nline two"),
		Retry: 1500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("WriteSSE: %v", err)
	}
	want := "id: 42\nevent: delta\nretry: 1500\ndata: line one\ndata: line two\n\n"
	if buffer.String() != want {
		t.Fatalf("frame = %q, want %q", buffer.String(), want)
	}
}

func TestWriteSSEOmitsEmptyFields(t *testing.T) {
	var buffer bytes.Buffer
	if err := WriteSSE(&buffer, SSEFrame{Event: "changed", Data: []byte(`{"ok":true}`)}); err != nil {
		t.Fatalf("WriteSSE: %v", err)
	}
	if strings.Contains(buffer.String(), "id:") || strings.Contains(buffer.String(), "retry:") {
		t.Fatalf("empty fields must be omitted: %q", buffer.String())
	}
	if buffer.String() != "event: changed\ndata: {\"ok\":true}\n\n" {
		t.Fatalf("frame = %q", buffer.String())
	}

	buffer.Reset()
	if err := WriteSSE(&buffer, SSEFrame{}); err != nil {
		t.Fatalf("WriteSSE empty: %v", err)
	}
	if buffer.String() != "\n" {
		t.Fatalf("empty frame = %q, want a single blank line", buffer.String())
	}
	if err := WriteSSE(nil, SSEFrame{}); err == nil {
		t.Fatal("nil writer should fail")
	}
}

func TestParseCursor(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/stream?after=5", nil)
	request.Header.Set("Last-Event-ID", "9")
	cursor, err := ParseCursor(request, CursorMax)
	if err != nil {
		t.Fatalf("ParseCursor: %v", err)
	}
	if cursor != "9" {
		t.Fatalf("cursor = %q, want 9", cursor)
	}

	request = httptest.NewRequest(http.MethodGet, "/stream?after=9", nil)
	request.Header.Set("Last-Event-ID", "5")
	cursor, err = ParseCursor(request, CursorHeaderFirst)
	if err != nil {
		t.Fatalf("ParseCursor: %v", err)
	}
	if cursor != "5" {
		t.Fatalf("header-first cursor = %q, want 5", cursor)
	}

	request = httptest.NewRequest(http.MethodGet, "/stream?after=bad", nil)
	if _, err := ParseCursor(request, CursorMax); err == nil {
		t.Fatal("invalid query cursor should fail")
	}
	if _, err := ParseCursor(nil, CursorMax); err == nil {
		t.Fatal("nil request should fail")
	}
}

// TestSSEReplayPaginatesBeforeLive is the regression for the reviewer's
// TestReviewSSEReplayPagination: with three retained events and a page size of
// two, the handler must finish replaying seq 3 before live seq 4.
func TestSSEReplayPaginatesBeforeLive(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{ReplayCapacity: 8})
	scope := testScope("sse-pages")
	for _, seq := range []int64{1, 2, 3} {
		bus.Publish(context.Background(), Envelope{Type: "delta", Scope: scope, Seq: seq})
	}
	handler := NewSSEHandler(bus, SSEConfig{Replay: bus, ReplayLimit: 2, Heartbeat: time.Hour})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.Serve(w, r, scope)
	}))
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 3 * time.Second}

	response, err := client.Get(server.URL + "/stream?after=0")
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	if frame := readSSEFrame(t, reader); frame != ": connected" {
		t.Fatalf("first frame = %q", frame)
	}
	for _, want := range []int64{1, 2} {
		if got := frameEnvelope(t, nextSSEEventFrame(t, reader)).Seq; got != want {
			t.Fatalf("first page: got seq %d, want %d", got, want)
		}
	}
	bus.Publish(context.Background(), Envelope{Type: "delta", Scope: scope, Seq: 4})
	if got := frameEnvelope(t, nextSSEEventFrame(t, reader)).Seq; got != 3 {
		t.Fatalf("replay was silently truncated: next seq=%d, want retained historical seq=3", got)
	}
	if got := frameEnvelope(t, nextSSEEventFrame(t, reader)).Seq; got != 4 {
		t.Fatalf("live continuation after replay: got seq %d, want 4", got)
	}
}

// TestSSEReplayPaginationFailureBeforeHeaders covers the explicit-failure
// branch: a ReplaySource that does not advance must fail with 500 before any
// SSE headers are committed.
func TestSSEReplayPaginationFailureBeforeHeaders(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scope := testScope("sse-stuck")
	handler := NewSSEHandler(bus, SSEConfig{
		Replay:      stuckReplaySource{},
		ReplayLimit: 1,
	})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/stream?after=0", nil)
	handler.Serve(recorder, request, scope)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("SSE headers were written before pagination failed: %q", contentType)
	}
}

// TestSSEReplayPaginationSafetyCap covers the total replay cap branch.
func TestSSEReplayPaginationSafetyCap(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scope := testScope("sse-cap")
	handler := NewSSEHandler(bus, SSEConfig{
		Replay:      endlessReplaySource{},
		ReplayLimit: 1024,
	})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/stream?after=0", nil)
	handler.Serve(recorder, request, scope)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("SSE headers were written before the safety cap failed: %q", contentType)
	}
}

func TestSSEHandlerOmitsUnsafeCursorID(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scope := testScope("sse-unsafe-cursor")
	handler := NewSSEHandler(bus, SSEConfig{Heartbeat: time.Hour})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.Serve(w, r, scope)
	}))
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 3 * time.Second}

	response, err := client.Get(server.URL + "/stream")
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	if frame := readSSEFrame(t, reader); frame != ": connected" {
		t.Fatalf("first frame = %q", frame)
	}
	bus.Publish(context.Background(), Envelope{
		ID: "bad\nid", Type: "changed", Scope: scope, Seq: 0,
	})
	frame := nextSSEEventFrame(t, reader)
	for _, line := range strings.Split(frame, "\n") {
		if strings.HasPrefix(line, "id:") {
			t.Fatalf("unsafe envelope ID leaked into an SSE id line: %q", frame)
		}
	}
}

func TestSSEHandlerStreamsReplayAndLive(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scope := testScope("sse-room")
	for _, seq := range []int64{1, 2} {
		bus.Publish(context.Background(), Envelope{
			ID: "evt-" + string(rune('0'+seq)), Type: "changed", Scope: scope, Seq: seq,
			Payload: json.RawMessage(`{"seq":` + string(rune('0'+seq)) + `}`),
		})
	}
	handler := NewSSEHandler(bus, SSEConfig{
		Heartbeat: time.Hour,
		Replay:    bus,
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.Serve(w, r, scope)
	}))
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 3 * time.Second}

	response, err := client.Get(server.URL + "/stream?after=0")
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", response.StatusCode)
	}
	for header, want := range map[string]string{
		"Content-Type":      "text/event-stream; charset=utf-8",
		"Cache-Control":     "no-cache, no-transform",
		"Connection":        "keep-alive",
		"X-Accel-Buffering": "no",
	} {
		if got := response.Header.Get(header); got != want {
			t.Fatalf("%s = %q, want %q", header, got, want)
		}
	}

	reader := bufio.NewReader(response.Body)
	if frame := readSSEFrame(t, reader); frame != ": connected" {
		t.Fatalf("first frame = %q, want connected comment", frame)
	}
	for _, wantSeq := range []int64{1, 2} {
		frame := nextSSEEventFrame(t, reader)
		if !strings.Contains(frame, "event: changed") {
			t.Fatalf("frame missing event type: %q", frame)
		}
		if !strings.Contains(frame, "id: "+string(rune('0'+wantSeq))) {
			t.Fatalf("frame missing id %d: %q", wantSeq, frame)
		}
		envelope := frameEnvelope(t, frame)
		if envelope.Seq != wantSeq {
			t.Fatalf("replayed seq = %d, want %d", envelope.Seq, wantSeq)
		}
	}

	bus.Publish(context.Background(), Envelope{
		ID: "evt-3", Type: "changed", Scope: scope, Seq: 3,
		Payload: json.RawMessage(`{"seq":3}`),
	})
	frame := nextSSEEventFrame(t, reader)
	if !strings.Contains(frame, "id: 3") {
		t.Fatalf("live frame missing id 3: %q", frame)
	}
	if envelope := frameEnvelope(t, frame); envelope.Seq != 3 {
		t.Fatalf("live seq = %d, want 3", envelope.Seq)
	}
}

// TestSSEHandlerDedupesReplayAndLiveOverlap forces the subscribe/replay race:
// the replay source publishes an event that is simultaneously returned as
// history. The live copy must be suppressed by the per-stream dedup window.
func TestSSEHandlerDedupesReplayAndLiveOverlap(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scope := testScope("sse-dedup")
	overlap := Envelope{ID: "overlap", Type: "changed", Scope: scope, Seq: 7}
	replay := &publishingReplaySource{bus: bus, envelope: overlap}
	handler := NewSSEHandler(bus, SSEConfig{
		Heartbeat: time.Hour,
		Replay:    replay,
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.Serve(w, r, scope)
	}))
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 3 * time.Second}

	response, err := client.Get(server.URL + "/stream?after=0")
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	if frame := readSSEFrame(t, reader); frame != ": connected" {
		t.Fatalf("first frame = %q", frame)
	}
	if frame := nextSSEEventFrame(t, reader); !strings.Contains(frame, "id: 7") {
		t.Fatalf("replay frame = %q", frame)
	}

	bus.Publish(context.Background(), Envelope{ID: "next", Type: "changed", Scope: scope, Seq: 8})
	frame := nextSSEEventFrame(t, reader)
	if !strings.Contains(frame, "id: 8") {
		t.Fatalf("duplicate live overlap was not dropped, next frame = %q", frame)
	}
}

func TestSSEHandlerWritesRetry(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scope := testScope("sse-retry")
	handler := NewSSEHandler(bus, SSEConfig{Heartbeat: time.Hour, Retry: 1500 * time.Millisecond})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.Serve(w, r, scope)
	}))
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 3 * time.Second}

	response, err := client.Get(server.URL + "/stream")
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	if frame := readSSEFrame(t, reader); frame != ": connected" {
		t.Fatalf("first frame = %q", frame)
	}
	if frame := readSSEFrame(t, reader); frame != "retry: 1500" {
		t.Fatalf("retry frame = %q", frame)
	}
}

func TestSSEHandlerHeartbeat(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scope := testScope("sse-heartbeat")
	handler := NewSSEHandler(bus, SSEConfig{Heartbeat: 20 * time.Millisecond})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.Serve(w, r, scope)
	}))
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 2 * time.Second}

	response, err := client.Get(server.URL + "/stream")
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	if frame := readSSEFrame(t, reader); frame != ": connected" {
		t.Fatalf("first frame = %q", frame)
	}
	for {
		frame := readSSEFrame(t, reader)
		if frame == ": heartbeat" {
			return
		}
	}
}

func TestSSEHandlerRejectsInvalidCursorBeforeHeaders(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	handler := NewSSEHandler(bus, SSEConfig{})
	scope := testScope("sse-invalid")
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/stream?after=bad", nil)
	handler.Serve(recorder, request, scope)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("SSE headers must not be written for an invalid cursor: %q", contentType)
	}

	request = httptest.NewRequest(http.MethodGet, "/stream", nil)
	request.Header.Set("Last-Event-ID", "bad")
	handler = NewSSEHandler(bus, SSEConfig{MergePolicy: CursorMergePolicy(99)})
	recorder = httptest.NewRecorder()
	handler.Serve(recorder, request, scope)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unknown policy status = %d, want 400", recorder.Code)
	}
}

func TestSSEHandlerCancellationClosesSubscription(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scope := testScope("sse-cancel")
	recorder := newRecordingSubscriber(bus)
	handler := NewSSEHandler(recorder, SSEConfig{Heartbeat: time.Hour})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.Serve(w, r, scope)
	}))
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 3 * time.Second}

	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/stream", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	reader := bufio.NewReader(response.Body)
	if frame := readSSEFrame(t, reader); frame != ": connected" {
		t.Fatalf("first frame = %q", frame)
	}
	subscription := recorder.waitReady(t)
	cancel()
	_ = response.Body.Close()
	waitClosed(t, subscription.Done())
	if subscription.Err() != nil {
		t.Fatalf("request cancellation should close cleanly, got %v", subscription.Err())
	}
}

type publishingReplaySource struct {
	bus      *MemoryBus
	envelope Envelope
}

func (p *publishingReplaySource) Replay(ctx context.Context, scope Scope, after Cursor, limit int) ([]Envelope, error) {
	p.bus.Publish(ctx, p.envelope)
	return []Envelope{p.envelope}, nil
}

type stuckReplaySource struct{}

func (stuckReplaySource) Replay(ctx context.Context, scope Scope, after Cursor, limit int) ([]Envelope, error) {
	return []Envelope{{Type: "delta", Scope: scope, Seq: 1}}, nil
}

type endlessReplaySource struct{}

func (endlessReplaySource) Replay(ctx context.Context, scope Scope, after Cursor, limit int) ([]Envelope, error) {
	var start int64
	if after != "" {
		value, err := strconv.ParseInt(string(after), 10, 64)
		if err != nil {
			return nil, ErrInvalidCursor
		}
		start = value
	}
	page := make([]Envelope, 0, limit)
	for index := 1; index <= limit; index++ {
		page = append(page, Envelope{Type: "delta", Scope: scope, Seq: start + int64(index)})
	}
	return page, nil
}

func readSSEFrame(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	var lines []string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE frame: %v", err)
		}
		line = strings.TrimSuffix(line, "\n")
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			return strings.Join(lines, "\n")
		}
		lines = append(lines, line)
	}
}

func nextSSEEventFrame(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	for {
		frame := readSSEFrame(t, reader)
		if frame == "" || strings.HasPrefix(frame, ":") || strings.HasPrefix(frame, "retry:") {
			continue
		}
		return frame
	}
}

func frameEnvelope(t *testing.T, frame string) Envelope {
	t.Helper()
	for _, line := range strings.Split(frame, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var envelope Envelope
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &envelope); err != nil {
			t.Fatalf("decode frame data: %v", err)
		}
		return envelope
	}
	t.Fatalf("frame has no data line: %q", frame)
	return Envelope{}
}
