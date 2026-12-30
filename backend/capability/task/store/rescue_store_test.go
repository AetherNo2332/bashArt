package store

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
)

// seedRescueableTask finishes a failed task whose provider call succeeded but
// whose result persistence failed, with one registered produced resource. The
// rescue eligibility facts read back are the same facts the rescue gate checks.
func seedRescueableTask(ctx context.Context, s *S, now time.Time) {
	draft := sqliteDraft("task-1", "order-1", now, "a cat")
	if err := insertSubmitted(ctx, s, draft); err != nil {
		panic(err)
	}
	if _, _, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", now, time.Minute); err != nil {
		panic(err)
	}
	if err := s.FinishTask(ctx, "task-1", "worker-1", 2, api.Completion{
		Status:                 "failed",
		Error:                  "result persistence failed",
		ProviderSucceeded:      true,
		ResultPersistenceFailed: true,
		Resources:              []api.TaskResource{{ID: "asset-1", Kind: "image", Role: "output"}},
	}, now); err != nil {
		panic(err)
	}
}

func TestSQLite_RescueFactsReadEligibilityProjection(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	seedRescueableTask(ctx, s, now)

	facts, found, err := s.LoadRescueFacts(ctx, "user-1", "task-1")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if facts.Status != "failed" || facts.OrderID != "order-1" || facts.TargetKind != "workbench" ||
		facts.TargetID != "user-1" || facts.ConsumerKind != "workbench" {
		t.Fatalf("facts identity = %+v", facts)
	}
	if !facts.ProviderSucceeded || !facts.ResultPersistFailed {
		t.Fatalf("eligibility flags = %+v", facts)
	}
	if len(facts.Resources) != 1 || facts.Resources[0].ID != "asset-1" || facts.Resources[0].Kind != "image" {
		t.Fatalf("resources = %+v", facts.Resources)
	}
	if facts.CheckpointJSON != "" {
		t.Fatalf("checkpoint = %q", facts.CheckpointJSON)
	}

	// A foreign or missing row answers found=false, never another owner's facts.
	if _, found, err := s.LoadRescueFacts(ctx, "user-2", "task-1"); err != nil || found {
		t.Fatalf("foreign found=%v err=%v", found, err)
	}
	if _, found, err := s.LoadRescueFacts(ctx, "user-1", "missing-task"); err != nil || found {
		t.Fatalf("missing found=%v err=%v", found, err)
	}
}

func TestSQLite_RescueCheckpointPersistsOwnerScoped(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	seedRescueableTask(ctx, s, now)

	checkpoint := `{"manual_attempts":1,"last_manual_at":"2026-12-28T10:00:00Z"}`
	if err := s.SaveRescueCheckpoint(ctx, "user-1", "task-1", checkpoint, now); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}
	facts, found, err := s.LoadRescueFacts(ctx, "user-1", "task-1")
	if err != nil || !found || facts.CheckpointJSON != checkpoint {
		t.Fatalf("checkpoint facts=%+v found=%v err=%v", facts, found, err)
	}

	// The guarded update never touches another owner's row.
	if err := s.SaveRescueCheckpoint(ctx, "user-2", "task-1", checkpoint, now); err != api.ErrNotFound {
		t.Fatalf("foreign save err = %v, want ErrNotFound", err)
	}
}
