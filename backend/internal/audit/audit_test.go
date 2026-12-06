package audit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type memoryWriter struct {
	records []Record
	err     error
}

func (w *memoryWriter) WriteAudit(_ context.Context, record Record) error {
	if w.err != nil {
		return w.err
	}
	w.records = append(w.records, record)
	return nil
}

func TestWithAuditRequiresActor(t *testing.T) {
	writer := &memoryWriter{}
	err := WithAudit(context.Background(), writer, NewEvent("", ActionChannelCreate, TargetModelChannel, "ch-1"))
	if err != ErrActorRequired {
		t.Fatalf("err = %v", err)
	}
	if len(writer.records) != 0 {
		t.Fatal("should not write")
	}
}

func TestWithAuditRequiresAction(t *testing.T) {
	writer := &memoryWriter{}
	if err := WithAudit(context.Background(), writer, NewEvent("u1", "", TargetModelChannel, "ch-1")); err != ErrActionRequired {
		t.Fatalf("err = %v", err)
	}
}

func TestWithAuditRedactsMetadataAndSummary(t *testing.T) {
	writer := &memoryWriter{}
	event := NewEvent("u1", ActionChannelCreate, TargetModelChannel, "ch-1").
		WithSummary("create at https://upstream.local/v1 with token=abc").
		WithReason(ReasonSucceeded).
		WithCorrelation("req-1", "trace-1").
		WithMetadata(Metadata{"apiKey": "secret", "channelId": "ch-1"})
	if err := WithAudit(context.Background(), writer, event); err != nil {
		t.Fatal(err)
	}
	if len(writer.records) != 1 {
		t.Fatalf("records = %d", len(writer.records))
	}
	record := writer.records[0]
	if strings.Contains(record.Summary, "upstream.local") || strings.Contains(record.Summary, "abc") {
		t.Fatalf("summary leaked: %s", record.Summary)
	}
	if record.RequestID != "req-1" || record.TraceID != "trace-1" || record.Reason != "succeeded" {
		t.Fatalf("correlation lost: %+v", record)
	}
	var metadata map[string]any
	if err := json.Unmarshal([]byte(record.MetadataJSON), &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata["apiKey"] != "[REDACTED]" {
		t.Fatalf("apiKey = %v", metadata["apiKey"])
	}
	if metadata["channelId"] != "ch-1" {
		t.Fatalf("channelId = %v", metadata["channelId"])
	}
}

func TestWithAuditPropagatesWriterError(t *testing.T) {
	writer := &memoryWriter{err: context.DeadlineExceeded}
	err := WithAudit(context.Background(), writer, NewEvent("u1", ActionChannelDelete, TargetModelChannel, "ch-1"))
	if err != context.DeadlineExceeded {
		t.Fatalf("err = %v", err)
	}
}

func TestWithAuditRequiresWriter(t *testing.T) {
	if err := WithAudit(context.Background(), nil, NewEvent("u1", ActionChannelDelete, TargetModelChannel, "ch-1")); err == nil {
		t.Fatal("expected error")
	}
}

func TestEmptyMetadataJSON(t *testing.T) {
	writer := &memoryWriter{}
	if err := WithAudit(context.Background(), writer, NewEvent("u1", ActionChannelDelete, TargetModelChannel, "ch-1")); err != nil {
		t.Fatal(err)
	}
	if writer.records[0].MetadataJSON != "" {
		t.Fatalf("metadata = %q", writer.records[0].MetadataJSON)
	}
}
