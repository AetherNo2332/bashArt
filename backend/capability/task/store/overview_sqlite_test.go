package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/sqldb"
)

// AdminTaskCounts and ListQueuedTasks are the global overview reads for the
// admin surface. The store aggregates task-owned rows only: another owner's
// rows are still counted globally (the overview is cross-user), but the
// unbilled control lease (agent.run control path) is excluded the same way
// ActiveCount excludes it. Terminal tasks never enter the non-terminal
// snapshot.
func TestSQLite_OverviewCountsAndQueuedSnapshot(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)

	insertPaid := func(taskID, userID, status string, at time.Time) {
		t.Helper()
		draft := sqliteDraft(taskID, "order-"+taskID, now, taskID)
		draft.Principal.UserID = userID
		draft.KeyHash = "keyhash-" + taskID
		draft.Fingerprint = "fp-" + taskID
		draft.Submission.IdempotencyKey = "key-" + taskID
		if err := insertSubmitted(ctx, s, draft); err != nil {
			t.Fatalf("insert %s: %v", taskID, err)
		}
		if _, err := db.Exec(`UPDATE tasks SET status = ?, created_at = ?, updated_at = ? WHERE id = ?`,
			status, sqldb.TimeText(at), sqldb.TimeText(at), taskID); err != nil {
			t.Fatalf("set %s status/timestamp: %v", taskID, err)
		}
	}

	insertPaid("task-running", "user-1", "running", now.Add(time.Second))
	insertPaid("task-queued", "user-1", "queued", now.Add(2*time.Second))
	insertPaid("task-other", "user-2", "queued", now.Add(3*time.Second))
	insertPaid("task-succeeded", "user-1", "succeeded", now.Add(4*time.Second))
	insertPaid("task-failed", "user-1", "failed", now.Add(5*time.Second))
	insertPaid("task-canceled", "user-1", "canceled", now.Add(6*time.Second))

	// Control lease: internal control work, excluded from counts and snapshot.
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

	counts, err := s.AdminTaskCounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantCounts := api.AdminTaskCounts{Total: 6, Queued: 2, Running: 1, Succeeded: 1, Failed: 1, Canceled: 1}
	if counts != wantCounts {
		t.Fatalf("counts = %+v, want %+v", counts, wantCounts)
	}

	// The snapshot holds only the three non-terminal paid tasks, oldest first.
	page, err := s.ListQueuedTasks(ctx, api.AdminQueueQuery{Page: 1, PageSize: api.DefaultTaskPageSize})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("snapshot total=%d items=%d", page.Total, len(page.Items))
	}
	wantIDs := []string{"task-running", "task-queued", "task-other"}
	for i, id := range wantIDs {
		if page.Items[i].ID != id {
			t.Fatalf("item %d = %s, want %s (snapshot = %+v)", i, page.Items[i].ID, id, page.Items)
		}
	}

	// Pagination: oldest first, one item per page.
	page, err = s.ListQueuedTasks(ctx, api.AdminQueueQuery{Page: 1, PageSize: 2})
	if err != nil || page.Total != 3 || len(page.Items) != 2 || page.Items[0].ID != "task-running" ||
		page.Items[1].ID != "task-queued" {
		t.Fatalf("page 1 = %+v err=%v", page, err)
	}
	page, err = s.ListQueuedTasks(ctx, api.AdminQueueQuery{Page: 2, PageSize: 2})
	if err != nil || page.Total != 3 || len(page.Items) != 1 || page.Items[0].ID != "task-other" {
		t.Fatalf("page 2 = %+v err=%v", page, err)
	}

	// Invalid pagination fails closed before any read widens scope.
	if _, err := s.ListQueuedTasks(ctx, api.AdminQueueQuery{Page: 0}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("page 0 err = %v, want ErrInvalid", err)
	}
	if _, err := s.ListQueuedTasks(ctx, api.AdminQueueQuery{PageSize: api.MaxTaskPageSize + 1}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("oversize page size err = %v, want ErrInvalid", err)
	}
}
