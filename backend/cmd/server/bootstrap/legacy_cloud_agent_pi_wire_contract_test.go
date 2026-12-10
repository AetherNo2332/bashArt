package bootstrap

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
)

// piToolBatchBody is the exact body agent/src/bridge.ts sends for
// POST /internal-agent/runs/:id/tool-batches.
//
// It must stay byte-compatible with the Node producer:
//
//	bridge.startToolBatch → { taskId, calls: PiToolCall[] }
//	PiToolCall = { id, type: "function", function: { name, arguments }, thoughtSignature? }
//	callsFromAssistant() always sets type: "function".
//
// The route decodes with DisallowUnknownFields, so any field the producer sends
// but the Go struct does not declare rejects the WHOLE batch with an empty 400.
const piToolBatchBody = `{"taskId":"task-wire","calls":[{"id":"call_1","type":"function",` +
	`"function":{"name":"canvas_get_state","arguments":"{}"}}]}`

// decodeStrict mirrors the decoder configuration of
// backend/internal/handler/internal_agent.go for /tool-batches: MaxBytesReader is
// not part of this test, but DisallowUnknownFields and the trailing-token check are.
func decodeStrict(t *testing.T, body string, target any) error {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader([]byte(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return err
	}
	return nil
}

// TestPiToolBatchAcceptsTheNodeProducerShape pins the internal wire contract for
// tool batches.
//
// Regression: `cloudAgentCall` declared only id/function, so the `type` marker the
// Node producer always sends was "unknown" and every batch was rejected with HTTP
// 400 in ~50µs (empty body). The worker retried forever while still renewing its
// lease, so neither lease expiry nor the stalled-run watchdog could terminate the
// run — it stayed in `running` indefinitely and the canvas Agent never completed.
func TestPiToolBatchAcceptsTheNodeProducerShape(t *testing.T) {
	var request PiToolBatchRequest
	if err := decodeStrict(t, piToolBatchBody, &request); err != nil {
		t.Fatalf("the Node tool-batch body was rejected by the strict decoder: %v", err)
	}
	if len(request.Calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(request.Calls))
	}
	call := request.Calls[0]
	if call.ID != "call_1" {
		t.Fatalf("id = %q", call.ID)
	}
	if call.Type != "function" {
		t.Fatalf("type = %q, want function", call.Type)
	}
	if call.Function.Name != "canvas_get_state" {
		t.Fatalf("function.name = %q", call.Function.Name)
	}
	if call.Function.Arguments == "" {
		t.Fatal("function.arguments must survive decoding")
	}
}

// TestPiToolBatchAcceptsThoughtSignature: some upstreams return a reasoning
// signature on the tool call; the producer forwards it, so the contract must too.
func TestPiToolBatchAcceptsThoughtSignature(t *testing.T) {
	body := `{"taskId":"task-wire","calls":[{"id":"call_2","type":"function","thoughtSignature":"sig-abc",` +
		`"function":{"name":"canvas_get_state","arguments":"{}"}}]}`
	var request PiToolBatchRequest
	if err := decodeStrict(t, body, &request); err != nil {
		t.Fatalf("thoughtSignature was rejected by the strict decoder: %v", err)
	}
	if request.Calls[0].ThoughtSignature != "sig-abc" {
		t.Fatalf("thoughtSignature = %q", request.Calls[0].ThoughtSignature)
	}
}

func TestPiSnapshotPreservesCanonicalAndSchemaObjects(t *testing.T) {
	s, _, run := piAgentTestLeasedFixture(t)
	snapshot, err := s.PiAgentSnapshot("user", run.ID, run.LeaseOwner)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Tools) == 0 {
		t.Fatal("snapshot must carry eligible tools")
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Canonical map[string]json.RawMessage `json:"canonical"`
		Tools     []struct {
			Parameters map[string]json.RawMessage `json:"parameters"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("canonical and tool parameters must remain JSON objects: %v", err)
	}
	if len(wire.Canonical) == 0 || len(wire.Tools) != len(snapshot.Tools) {
		t.Fatalf("snapshot wire fields changed: %s", data)
	}
	canonical := piSnapshotCanonicalForTest(t, snapshot)
	if canonical.SystemPrompt == "" || len(canonical.Tools) == 0 {
		t.Fatalf("canonical projection lost the frozen prompt or tools: %+v", canonical)
	}
	for _, tool := range wire.Tools {
		if len(tool.Parameters) == 0 {
			t.Fatal("tool parameters lost the frozen schema")
		}
	}
}

func TestPiSnapshotRejectsUnserializableSchema(t *testing.T) {
	state := cloudAgentRuntime{Canonical: canonicalAgentRequest{
		Tools: []map[string]any{{"function": map[string]any{
			"name": "canvas_get_state", "parameters": map[string]any{"invalid": make(chan int)},
		}}},
	}}
	if _, err := piSnapshotToolSpecs(&state); err == nil {
		t.Fatal("invalid schemas must fail before a worker receives the snapshot")
	}
}
