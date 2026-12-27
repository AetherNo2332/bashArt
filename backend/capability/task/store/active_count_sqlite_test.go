package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"bashart/backend/capability/task/api"
)

// ActiveCount is the occupancy read behind the per-account active_task_limit
// ceiling: queued and running tasks of one owner count, terminal tasks do not,
// another owner's tasks never count, and the unbilled control lease (the
// agent.run control path) is excluded the way the legacy count excluded
// agent-internal operations.
func TestSQLite_ActiveCountCountsNonTerminalTasksPerOwner(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	insert := func(taskID, userID, status string) {
		t.Helper()
		draft := sqliteDraft(taskID, "order-"+taskID, now, taskID)
		draft.Principal.UserID = userID
		draft.KeyHash = "keyhash-" + taskID
		draft.Fingerprint = "fp-" + taskID
		draft.Submission.IdempotencyKey = "key-" + taskID
		if err := insertSubmitted(ctx, s, draft); err != nil {
			t.Fatalf("insert %s: %v", taskID, err)
		}
		if status != "queued" {
			if _, err := db.Exec(`UPDATE tasks SET status = ? WHERE id = ?`, status, taskID); err != nil {
				t.Fatalf("set %s status: %v", taskID, err)
			}
		}
	}
	insert("task-queued", "user-1", "queued")
	insert("task-running", "user-1", "running")
	insert("task-succeeded", "user-1", "succeeded")
	insert("task-failed", "user-1", "failed")
	insert("task-canceled", "user-1", "canceled")
	insert("task-other-owner", "user-2", "queued")

	control := sqliteDraft("task-control", "", now, "agent")
	control.Prepared = api.Prepared{TaskType: "agent_run", Capability: "agent.run", Operation: "run",
		Unbilled: true, InputJSON: json.RawMessage(`{}`), PlanJSON: json.RawMessage(`{}`)}
	control.KeyHash = "keyhash-control"
	control.Fingerprint = "fp-control"
	if err := s.InsertControlTask(ctx, control); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE tasks SET status = 'running' WHERE id = ?`, control.TaskID); err != nil {
		t.Fatal(err)
	}

	count, err := s.ActiveCount(ctx, "user-1")
	if err != nil || count != 2 {
		t.Fatalf("user-1 active count = %d err=%v, want 2", count, err)
	}
	if count, err := s.ActiveCount(ctx, "user-2"); err != nil || count != 1 {
		t.Fatalf("user-2 active count = %d err=%v, want 1", count, err)
	}
	if count, err := s.ActiveCount(ctx, "user-none"); err != nil || count != 0 {
		t.Fatalf("unknown owner active count = %d err=%v, want 0", count, err)
	}
	if _, err := s.ActiveCount(ctx, "  "); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank owner err = %v, want ErrInvalid", err)
	}

	// A task reaching a terminal state frees its slot.
	if _, err := db.Exec(`UPDATE tasks SET status = 'succeeded' WHERE id = 'task-queued'`); err != nil {
		t.Fatal(err)
	}
	if count, err := s.ActiveCount(ctx, "user-1"); err != nil || count != 1 {
		t.Fatalf("active count after terminal transition = %d err=%v, want 1", count, err)
	}
}
