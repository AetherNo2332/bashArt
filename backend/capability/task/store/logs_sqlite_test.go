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

func insertTaskLog(t *testing.T, s *S, id, taskID, level, message, payload string, at time.Time) {
	t.Helper()
	if _, err := s.db.Exec(context.Background(),
		`INSERT INTO task_logs (id, task_id, level, message, payload_json, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, taskID, level, message, payload, sqldb.TimeText(at)); err != nil {
		t.Fatalf("insert task log %s: %v", id, err)
	}
}

// TestSQLite_ListTaskLogsIsTaskScopedNewestFirstAndPaged exercises the real
// task_logs SQL over real migrations: isolation by task id, newest-first order
// with the id tie-breaker, total count before pagination and the payload
// projection.
func TestSQLite_ListTaskLogsIsTaskScopedNewestFirstAndPaged(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("task-1", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	mustInsertControl(t, s, controlDraft("task-2", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))

	insertTaskLog(t, s, "log-a", "task-1", "info", "queued", "{}", base.Add(1*time.Second))
	insertTaskLog(t, s, "log-b", "task-1", "warn", "retrying provider poll", `{"attempt":1}`, base.Add(2*time.Second))
	insertTaskLog(t, s, "log-c", "task-2", "info", "other task", `{"task":"task-2"}`, base.Add(3*time.Second))
	// Two rows share created_at: the descending id tie-breaker is stable.
	insertTaskLog(t, s, "log-d1", "task-1", "error", "provider timeout", `{"code":"timeout"}`, base.Add(4*time.Second))
	insertTaskLog(t, s, "log-d2", "task-1", "info", "cleanup finished", "not-json", base.Add(4*time.Second))

	page, err := s.ListTaskLogs(ctx, "task-1", api.TaskLogQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 4 || page.Page != 1 || page.PageSize != 20 || len(page.Items) != 4 {
		t.Fatalf("page = total %d page %d size %d items %d", page.Total, page.Page, page.PageSize, len(page.Items))
	}
	wantIDs := []string{"log-d2", "log-d1", "log-b", "log-a"}
	for i, id := range wantIDs {
		if page.Items[i].ID != id {
			t.Fatalf("item %d = %s, want %s", i, page.Items[i].ID, id)
		}
	}
	if page.Items[0].Level != "info" || page.Items[0].Message != "cleanup finished" ||
		len(page.Items[0].Payload) != 0 || page.Items[0].CreatedAt.IsZero() {
		t.Fatalf("malformed payload row = %+v", page.Items[0])
	}
	if page.Items[1].Level != "error" || page.Items[1].Message != "provider timeout" ||
		string(page.Items[1].Payload) != `{"code":"timeout"}` || !page.Items[1].CreatedAt.Equal(base.Add(4*time.Second)) {
		t.Fatalf("newest payload row = %+v", page.Items[1])
	}
	if page.Items[2].Level != "warn" || string(page.Items[2].Payload) != `{"attempt":1}` {
		t.Fatalf("warn row = %+v", page.Items[2])
	}
	if len(page.Items[3].Payload) != 0 {
		t.Fatalf("empty object payload should be omitted, got %s", page.Items[3].Payload)
	}

	// Pagination: page 2 holds the next rows; a page past the end is empty
	// with the true total and a non-nil Items slice.
	page, err = s.ListTaskLogs(ctx, "task-1", api.TaskLogQuery{Page: 2, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 4 || len(page.Items) != 2 || page.Items[0].ID != "log-b" || page.Items[1].ID != "log-a" {
		t.Fatalf("page 2 = %+v", page)
	}
	page, err = s.ListTaskLogs(ctx, "task-1", api.TaskLogQuery{Page: 3, PageSize: 2})
	if err != nil || page.Items == nil || len(page.Items) != 0 || page.Total != 4 || page.Page != 3 {
		t.Fatalf("page past end = %+v err=%v", page, err)
	}

	// Another task's logs are never included; a task without logs answers an
	// empty, non-nil page with total zero.
	page, err = s.ListTaskLogs(ctx, "task-2", api.TaskLogQuery{Page: 1, PageSize: 20})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != "log-c" {
		t.Fatalf("task-2 page = %+v err=%v", page, err)
	}
	page, err = s.ListTaskLogs(ctx, "missing-task", api.TaskLogQuery{Page: 1, PageSize: 20})
	if err != nil || page.Items == nil || len(page.Items) != 0 || page.Total != 0 {
		t.Fatalf("missing task page = %+v err=%v", page, err)
	}
}

func TestSQLite_ListTaskLogsRejectsInvalidPaging(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newControlSQLite(t)
	for _, tc := range []struct {
		name  string
		task  string
		query api.TaskLogQuery
	}{
		{"blank_task", "  ", api.TaskLogQuery{Page: 1, PageSize: 20}},
		{"zero_page", "task-1", api.TaskLogQuery{Page: 0, PageSize: 20}},
		{"zero_size", "task-1", api.TaskLogQuery{Page: 1, PageSize: 0}},
		{"size_above_max", "task-1", api.TaskLogQuery{Page: 1, PageSize: api.MaxTaskLogPageSize + 1}},
		{"page_overflow", "task-1", api.TaskLogQuery{Page: int(1) << 62, PageSize: 100}},
	} {
		if _, err := s.ListTaskLogs(ctx, tc.task, tc.query); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("%s err = %v, want ErrInvalid", tc.name, err)
		}
	}
}

// TestSQLite_ListTaskLogsPayloadProjection pins the payload_json rules: valid
// JSON is exposed verbatim, the empty object/null are omitted, and malformed
// legacy payload text is dropped instead of failing the page.
func TestSQLite_ListTaskLogsPayloadProjection(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	insertTaskLog(t, s, "p1", "task-1", "info", "array", `[1,2]`, base.Add(1*time.Second))
	insertTaskLog(t, s, "p2", "task-1", "info", "null", `null`, base.Add(2*time.Second))
	insertTaskLog(t, s, "p3", "task-1", "info", "scalar", `"text"`, base.Add(3*time.Second))
	insertTaskLog(t, s, "p4", "task-1", "info", "broken", `{`, base.Add(4*time.Second))

	page, err := s.ListTaskLogs(ctx, "task-1", api.TaskLogQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 4 {
		t.Fatalf("items = %d", len(page.Items))
	}
	byID := map[string]api.TaskLogEntry{}
	for _, entry := range page.Items {
		byID[entry.ID] = entry
	}
	if got := string(byID["p1"].Payload); got != `[1,2]` {
		t.Fatalf("array payload = %q", got)
	}
	if got := string(byID["p3"].Payload); got != `"text"` {
		t.Fatalf("scalar payload = %q", got)
	}
	for _, id := range []string{"p2", "p4"} {
		if len(byID[id].Payload) != 0 {
			t.Fatalf("%s payload should be omitted, got %q", id, byID[id].Payload)
		}
	}
	// The page still serializes: every retained payload is valid JSON.
	if _, err := json.Marshal(page); err != nil {
		t.Fatalf("page does not marshal: %v", err)
	}
}
