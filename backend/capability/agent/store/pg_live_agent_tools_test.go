//go:build pg_live

package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestPG_Live_AgentToolBatchState(t *testing.T) {
	s, _, _ := openPGAgentStore(t)
	ctx := context.Background()
	_, run := seedRunWithSnapshot(t, s, "pg-tools-1", "run_pg_tools_1")
	first := json.RawMessage(`{"batch_id":"batch_1","state":"classified"}`)
	if _, found, err := s.GetToolBatch(ctx, "alice", run.ID, "batch_1"); err != nil || found {
		t.Fatalf("empty GetToolBatch: found=%v err=%v", found, err)
	}
	if err := s.SaveToolBatch(ctx, "alice", run.ID, "batch_1", first); err != nil {
		t.Fatalf("SaveToolBatch: %v", err)
	}
	got, found, err := s.GetToolBatch(ctx, "alice", run.ID, "batch_1")
	if err != nil || !found || string(got) != string(first) {
		t.Fatalf("GetToolBatch = %s found=%v err=%v", got, found, err)
	}
	if _, _, err := s.GetToolBatch(ctx, "bob", run.ID, "batch_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner GetToolBatch error = %v, want ErrNotFound", err)
	}
	if err := s.SaveToolBatch(ctx, "alice", run.ID, "batch_1", json.RawMessage(`{"batch_id":"other"}`)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("mismatched payload batch error = %v, want ErrInvalid", err)
	}
	second := json.RawMessage(`{"batch_id":"batch_1","state":"approved"}`)
	if err := s.SaveToolBatch(ctx, "alice", run.ID, "batch_1", second); err != nil {
		t.Fatalf("append SaveToolBatch: %v", err)
	}
	if got, found, err = s.GetToolBatch(ctx, "alice", run.ID, "batch_1"); err != nil || !found || string(got) != string(second) {
		t.Fatalf("latest GetToolBatch = %s found=%v err=%v", got, found, err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "succeeded"); err != nil {
		t.Fatalf("FinishRun: %v", err)
	}
	if err := s.SaveToolBatch(ctx, "alice", run.ID, "batch_1", first); !errors.Is(err, ErrConflict) {
		t.Fatalf("SaveToolBatch after terminal error = %v, want ErrConflict", err)
	}
}
