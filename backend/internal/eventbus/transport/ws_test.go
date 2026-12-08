package transport

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"yingce/backend/internal/eventbus/bus"
	"yingce/backend/internal/eventbus/contract"
)

func TestServeWSReceivesEnvelope(t *testing.T) {
	memoryBus := bus.NewMemoryBus(bus.MemoryBusOptions{})
	scope := testScope("ws-room")
	recorder := newRecordingSubscriber(memoryBus)
	conn := startWSTestServer(t, context.Background(), recorder, scope, WSConfig{Heartbeat: time.Hour})
	recorder.waitReady(t)

	envelope := contract.Envelope{
		ID: "evt-1", Type: "canvas_changed", Scope: scope, Seq: 4,
		Revision: 2, Payload: json.RawMessage(`{"nodeIds":["n1"]}`),
	}
	result := memoryBus.Publish(context.Background(), envelope)
	if result.Delivered != 1 {
		t.Fatalf("publish result: %+v", result)
	}

	var received contract.Envelope
	if err := json.Unmarshal(readWSMessage(t, conn), &received); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if received.ID != envelope.ID || received.Type != envelope.Type || received.Seq != envelope.Seq || received.Revision != envelope.Revision {
		t.Fatalf("received %+v", received)
	}
	if string(received.Payload) != string(envelope.Payload) {
		t.Fatalf("payload changed: %s", received.Payload)
	}
}

func TestServeWSShouldSendFiltersSelfEvents(t *testing.T) {
	memoryBus := bus.NewMemoryBus(bus.MemoryBusOptions{})
	scope := testScope("ws-filter")
	recorder := newRecordingSubscriber(memoryBus)
	conn := startWSTestServer(t, context.Background(), recorder, scope, WSConfig{
		Heartbeat: time.Hour,
		ShouldSend: func(envelope contract.Envelope) bool {
			return envelope.Type != "self"
		},
	})
	recorder.waitReady(t)

	memoryBus.Publish(context.Background(), contract.Envelope{ID: "self-1", Type: "self", Scope: scope, Seq: 1})
	memoryBus.Publish(context.Background(), contract.Envelope{ID: "other-1", Type: "other", Scope: scope, Seq: 2})

	var received contract.Envelope
	if err := json.Unmarshal(readWSMessage(t, conn), &received); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if received.Type != "other" || received.ID != "other-1" {
		t.Fatalf("self event was not filtered: %+v", received)
	}
}

func TestServeWSHeartbeat(t *testing.T) {
	memoryBus := bus.NewMemoryBus(bus.MemoryBusOptions{})
	scope := testScope("ws-heartbeat")
	recorder := newRecordingSubscriber(memoryBus)
	conn := startWSTestServer(t, context.Background(), recorder, scope, WSConfig{Heartbeat: 20 * time.Millisecond})
	recorder.waitReady(t)

	var heartbeat struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(readWSMessage(t, conn), &heartbeat); err != nil {
		t.Fatalf("decode heartbeat: %v", err)
	}
	if heartbeat.Type != "heartbeat" {
		t.Fatalf("message type = %q, want heartbeat", heartbeat.Type)
	}
}

func TestServeWSContextCancellationClosesConnection(t *testing.T) {
	memoryBus := bus.NewMemoryBus(bus.MemoryBusOptions{})
	scope := testScope("ws-cancel")
	recorder := newRecordingSubscriber(memoryBus)
	serverCtx, serverCancel := context.WithCancel(context.Background())
	conn := startWSTestServer(t, serverCtx, recorder, scope, WSConfig{Heartbeat: time.Hour})
	subscription := recorder.waitReady(t)

	serverCancel()
	readCtx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
	defer cancel()
	if _, _, err := conn.Read(readCtx); err == nil {
		t.Fatal("connection should close after the server context is cancelled")
	}
	waitClosed(t, subscription.Done())
}

func startWSTestServer(t *testing.T, ctx context.Context, subscriber bus.Subscriber, scope contract.Scope, config WSConfig) *websocket.Conn {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		subscription, err := subscriber.Subscribe(r.Context(), scope, "")
		if err != nil {
			_ = conn.Close(websocket.StatusInternalError, "subscribe failed")
			return
		}
		defer subscription.Close()
		_ = ServeWS(ctx, conn, subscription, config)
	}))
	t.Cleanup(server.Close)

	dialCtx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
	defer cancel()
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, _, err := websocket.Dial(dialCtx, url, nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close(websocket.StatusNormalClosure, "")
	})
	return conn
}

func readWSMessage(t *testing.T, conn *websocket.Conn) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
	defer cancel()
	_, payload, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read websocket message: %v", err)
	}
	return payload
}
