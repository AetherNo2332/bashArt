package handler

import (
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/eventbus/frame"
)

func TestRelayHeartbeatWaitsForCompleteSSEFrame(t *testing.T) {
	response := httptest.NewRecorder()
	relay := &relaySSE{writer: frame.NewSSEWriter(response), atFrame: true}
	if err := relay.heartbeat(0); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"data: secret", " data\r", "\n\r", "\n"} {
		if _, err := relay.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
		if err := relay.heartbeat(0); err != nil {
			t.Fatal(err)
		}
	}
	want := frame.SSEHeartbeatFrame + "data: secret data\r\n\r\n" + frame.SSEHeartbeatFrame
	if response.Body.String() != want {
		t.Fatalf("relay bytes %q, want %q", response.Body.String(), want)
	}
}
