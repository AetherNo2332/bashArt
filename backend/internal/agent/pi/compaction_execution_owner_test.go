package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	agentcontext "yingce/backend/internal/agent/context"
)

func TestCommitCompactionOwnerRejectsChangedSessionBeforeAppend(t *testing.T) {
	checkpoint := agentcontext.Checkpoint{Version: agentcontext.Version, HistorySummary: "history"}
	framed, err := agentcontext.Frame(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	parent := "leaf"
	boundary := CompactionBoundary{OperationID: "op", SourceLeafID: parent, FirstKeptEntryID: "keep", SourceDigest: "source", SessionRevision: 3, TokensBefore: 100}
	entry := CompactionCommitEntry{ParentID: &parent, FirstKeptEntryID: "keep", TokensBefore: 100, Summary: framed}
	details := CompactionDetails{SourceDigest: "source", CheckpointDigest: textDigest(framed)}
	var order []string
	ports := CompactionCommitPorts{
		Expected: func(CompactionCommitEntry) (agentcontext.Checkpoint, string, string, error) {
			order = append(order, "expected")
			return checkpoint, "fallback", "", nil
		},
		Session: func() (CompactionSession, error) {
			order = append(order, "session")
			return CompactionSession{ActiveRunID: "run", ActiveLeafID: parent, Revision: 4}, nil
		},
		Append: func(CompactionSession, CompactionCommitEntry) (int64, error) {
			order = append(order, "append")
			return 4, nil
		},
		Apply: func(agentcontext.Checkpoint, string, string) error { order = append(order, "apply"); return nil },
	}
	if _, err := CommitCompaction("run", "op", &boundary, CompactionCommitRequest{SessionRevision: 3}, entry, details, ports); err == nil {
		t.Fatal("accepted stale session")
	}
	if !reflect.DeepEqual(order, []string{"expected", "session"}) {
		t.Fatalf("stale session stages = %v", order)
	}
	cause := errors.New("append rejected")
	ports.Session = func() (CompactionSession, error) {
		return CompactionSession{ActiveRunID: "run", ActiveLeafID: parent, Revision: 3}, nil
	}
	ports.Append = func(CompactionSession, CompactionCommitEntry) (int64, error) {
		return 0, fmt.Errorf("append: %w", cause)
	}
	order = nil
	_, err = CommitCompaction("run", "op", &boundary, CompactionCommitRequest{SessionRevision: 3}, entry, details, ports)
	if !errors.Is(err, cause) || !reflect.DeepEqual(order, []string{"expected"}) {
		t.Fatalf("append failure: %v, stages = %v", err, order)
	}
}

func TestCompactionViewOwnerPreservesDetailsJSON(t *testing.T) {
	view := CompactionViewFromEntry(CompactionCommitEntry{Details: json.RawMessage(`{"protocolVersion":"canvas-pi-compaction/v1","operationId":"op","sourceDigest":"src","checkpointDigest":"cp"}`)}, 2)
	raw, err := json.Marshal(view.Details)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"protocolVersion":"canvas-pi-compaction/v1","operationId":"op","sourceDigest":"src","checkpointDigest":"cp"}`
	if string(raw) != want {
		t.Fatalf("details JSON = %s", raw)
	}
	raw, err = json.Marshal(CompactionView{OperationID: "op", Status: "prepared"})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"operationId":"op","status":"prepared"}` {
		t.Fatalf("prepared JSON = %s", raw)
	}
}

func TestVisionOwnerComparisonRemainsAtomic(t *testing.T) {
	plan, changed := QueueVision([]VisionImageFacts{{NodeID: "a", Purpose: "compare"}}, map[string]bool{"a": true, "b": true})
	if !changed || len(plan) != 1 || len(plan[0].Indices) != 0 || plan[0].Issue == "" {
		t.Fatalf("incomplete comparison plan = %+v", plan)
	}
	groups := []VisionGroupFacts{{Images: []VisionImageFacts{{Cost: 1}, {Cost: 1}}}, {Images: []VisionImageFacts{{Cost: 1}}}}
	positions, _, consumed := SelectVisionTail(groups, VisionBudget{MaxImages: 2, MaxCost: 2}, 0, 0, func(int) string { return "" })
	if len(positions) != 2 || consumed != 1 {
		t.Fatalf("batch = %v, consumed = %d", positions, consumed)
	}
	delivered := false
	if count := SettleVisionProjection(2, 1, []VisionDelivery{{NodeID: "a"}}, false, func(VisionDelivery) { delivered = true }); count != 0 || delivered {
		t.Fatal("rejected model step consumed images")
	}
}

func TestPiOwnerPortsFailClosed(t *testing.T) {
	if err := CommitMessage(MessageCheckpoint{}, nil, CheckpointCommitPorts{}); !errors.Is(err, ErrOwnerUnavailable) {
		t.Fatalf("checkpoint error = %v", err)
	}
	if _, err := BeginCompaction(CompactionStart{}, CompactionStartFacts{}, CompactionStartPorts{}); !errors.Is(err, ErrOwnerUnavailable) {
		t.Fatalf("start error = %v", err)
	}
	if _, err := NativeCompactionView(CompactionBoundary{}, nil); !errors.Is(err, ErrOwnerUnavailable) {
		t.Fatalf("native view error = %v", err)
	}
	if err := ProjectVisionTail(nil, 1, VisionTailPorts{}); !errors.Is(err, ErrOwnerUnavailable) {
		t.Fatalf("vision error = %v", err)
	}
}
