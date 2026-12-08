package frame

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func loadSSEContract(t *testing.T) (snapshot struct {
	HeartbeatIntervalMs int64  `json:"heartbeatIntervalMs"`
	HeartbeatFrame      string `json:"heartbeatFrame"`
	WriteTimeoutMs      int64  `json:"writeTimeoutMs"`
	CursorQuery         string `json:"cursorQuery"`
	CursorHeader        string `json:"cursorHeader"`
	GoldenFrame         string `json:"goldenFrame"`
}) {
	t.Helper()
	data, err := os.ReadFile("testdata/sse-contract.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestSSEContractSnapshot(t *testing.T) {
	snapshot := loadSSEContract(t)
	if snapshot.HeartbeatIntervalMs != DefaultSSEHeartbeatInterval.Milliseconds() {
		t.Errorf("heartbeat interval = %dms, snapshot %dms", DefaultSSEHeartbeatInterval.Milliseconds(), snapshot.HeartbeatIntervalMs)
	}
	if snapshot.HeartbeatFrame != SSEHeartbeatFrame {
		t.Errorf("heartbeat frame = %q, snapshot %q", SSEHeartbeatFrame, snapshot.HeartbeatFrame)
	}
	if snapshot.WriteTimeoutMs != SSEWriteTimeout.Milliseconds() {
		t.Errorf("write timeout = %dms, snapshot %dms", SSEWriteTimeout.Milliseconds(), snapshot.WriteTimeoutMs)
	}
	if snapshot.CursorQuery != SSECursorQuery || snapshot.CursorHeader != SSECursorHeader {
		t.Errorf("cursor query/header = %q/%q, snapshot %q/%q", SSECursorQuery, SSECursorHeader, snapshot.CursorQuery, snapshot.CursorHeader)
	}
}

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
	want := loadSSEContract(t).GoldenFrame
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
