package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
)

func listDraft(id, userID, targetKind, targetID, consumer, capability, taskType, logicalModelID, model string, at time.Time) api.Draft {
	d := sqliteDraft(id, "order-"+id, at, "prompt "+id)
	d.Principal.UserID = userID
	d.Principal.OwnerKind = "user"
	d.Submission.Target = api.Target{Kind: targetKind, ID: targetID}
	d.Submission.ConsumerKind = consumer
	d.Submission.IdempotencyKey = "key-" + id
	d.Submission.Intent.Capability = capability
	d.Submission.Intent.Model = logicalModelID
	d.Submission.Intent.Prompt = "prompt " + id
	d.Prepared.Capability = capability
	d.Prepared.TaskType = taskType
	d.Prepared.Operation = "op-" + capability
	d.Prepared.LogicalModelID = logicalModelID
	d.Prepared.Model = model
	d.Prepared.InputJSON = json.RawMessage(`{"prompt":"prompt ` + id + `"}`)
	d.Prepared.Reserve.Capability = capability
	d.KeyHash = "kh-" + id
	d.Fingerprint = "fp-" + id
	d.Grant.Subject = userID
	d.Grant.OwnerUserID = userID
	d.Now = at
	return d
}

// TestSQLite_ListTasksIsOwnerScopedFilteredAndPaged exercises the real SQL
// listing over real migrations: owner isolation, exact filters (including the
// canvas scope the capability resolves to target kind/id), newest-first order
// with a deterministic id tie-breaker, summary projection and pagination.
func TestSQLite_ListTasksIsOwnerScopedFilteredAndPaged(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now

	// Claimable tasks are inserted first so ClaimNext picks exactly the row
	// under test; creation times are chosen independently of insert order.
	mustInsertControl(t, s, listDraft("c2", "user-1", "canvas", "canvas-1", "canvas", "image", "canvas_image", "model-1", "mock-image", base.Add(2*time.Second)))
	claim2, ok, err := s.ClaimNext(ctx, "canvas", "", "", "worker-1", base.Add(10*time.Second), time.Minute)
	if err != nil || !ok || claim2.Task.TaskID != "c2" {
		t.Fatalf("claim c2 = %+v ok=%v err=%v", claim2.Task.TaskID, ok, err)
	}
	if err := s.FinishTask(ctx, "c2", "worker-1", claim2.Lease.Epoch, api.Completion{
		Status: "failed", Error: "upstream error",
	}, base.Add(11*time.Second)); err != nil {
		t.Fatalf("finish c2: %v", err)
	}

	mustInsertControl(t, s, listDraft("c3", "user-1", "canvas", "canvas-2", "canvas", "video", "canvas_video", "model-2", "mock-video", base.Add(3*time.Second)))
	claim3, ok, err := s.ClaimNext(ctx, "canvas", "", "", "worker-2", base.Add(12*time.Second), time.Minute)
	if err != nil || !ok || claim3.Task.TaskID != "c3" {
		t.Fatalf("claim c3 = %+v ok=%v err=%v", claim3.Task.TaskID, ok, err)
	}
	if err := s.FinishTask(ctx, "c3", "worker-2", claim3.Lease.Epoch, api.Completion{
		Status: "succeeded", Resources: []api.TaskResource{{ID: "res-1", Kind: "image", Role: "output"}},
	}, base.Add(13*time.Second)); err != nil {
		t.Fatalf("finish c3: %v", err)
	}

	mustInsertControl(t, s, listDraft("c1", "user-1", "canvas", "canvas-1", "canvas", "image", "canvas_image", "model-1", "mock-image", base.Add(time.Second)))
	mustInsertControl(t, s, listDraft("w1", "user-1", "workbench", "user-1", "workbench", "text", "canvas_text", "model-3", "mock-text", base.Add(4*time.Second)))
	if changed, err := s.FinishCanceled(ctx, "w1", 1, "queued", "user-1", "owner canceled", base.Add(14*time.Second)); err != nil || !changed {
		t.Fatalf("cancel w1 changed=%v err=%v", changed, err)
	}
	mustInsertControl(t, s, listDraft("u2c1", "user-2", "canvas", "canvas-1", "canvas", "image", "canvas_image", "model-1", "mock-image", base.Add(5*time.Second)))

	// Default listing: only user-1's four rows, newest first, complete summary.
	page, err := s.ListTasks(ctx, "user-1", api.TaskListQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{"w1", "c3", "c2", "c1"}
	if page.Total != 4 || page.Page != 1 || page.PageSize != 20 || len(page.Items) != len(wantOrder) {
		t.Fatalf("page = total %d page %d size %d items %d", page.Total, page.Page, page.PageSize, len(page.Items))
	}
	for i, id := range wantOrder {
		if page.Items[i].ID != id {
			t.Fatalf("item %d = %s, want %s", i, page.Items[i].ID, id)
		}
	}

	succeeded := page.Items[1]
	if succeeded.Type != "canvas_video" || succeeded.Capability != "video" || succeeded.Operation != "op-video" ||
		succeeded.ConsumerKind != "canvas" || succeeded.TargetKind != "canvas" || succeeded.TargetID != "canvas-2" ||
		succeeded.WorkbenchKind != "" || succeeded.Application != "" || succeeded.BusinessRef != "" ||
		succeeded.LogicalModelID != "model-2" || succeeded.Model != "mock-video" ||
		succeeded.Status != "succeeded" || succeeded.Stage != "completed" || succeeded.Progress != 100 ||
		succeeded.Attempts != 1 || succeeded.Error != "" || succeeded.CancelRequested ||
		succeeded.AuthorizedMicrocredits != 1000 || succeeded.CompletedAt.IsZero() ||
		succeeded.CreatedAt.IsZero() || succeeded.UpdatedAt.IsZero() {
		t.Fatalf("succeeded summary = %+v", succeeded)
	}
	if len(succeeded.Resources) != 1 || succeeded.Resources[0].ID != "res-1" || succeeded.Resources[0].Kind != "image" ||
		succeeded.Resources[0].Role != "output" {
		t.Fatalf("succeeded resources = %+v", succeeded.Resources)
	}
	failed := page.Items[2]
	if failed.Status != "failed" || failed.Error != "upstream error" || failed.Attempts != 1 ||
		failed.CompletedAt.IsZero() || failed.Resources == nil || len(failed.Resources) != 0 || failed.CancelRequested {
		t.Fatalf("failed summary = %+v", failed)
	}
	canceled := page.Items[0]
	if canceled.Status != "canceled" || !canceled.CancelRequested || canceled.Error != "owner canceled" ||
		canceled.CompletedAt.IsZero() || canceled.Resources == nil || len(canceled.Resources) != 0 {
		t.Fatalf("canceled summary = %+v", canceled)
	}
	queued := page.Items[3]
	if queued.Status != "queued" || queued.Stage != "queued" || queued.Progress != 0 || queued.Attempts != 0 ||
		queued.Error != "" || !queued.CompletedAt.IsZero() || queued.CancelRequested || queued.Resources == nil {
		t.Fatalf("queued summary = %+v", queued)
	}

	// Another owner sees only its own row, even for the same target scope.
	other, err := s.ListTasks(ctx, "user-2", api.TaskListQuery{Page: 1, PageSize: 20})
	if err != nil || other.Total != 1 || len(other.Items) != 1 || other.Items[0].ID != "u2c1" {
		t.Fatalf("user-2 page = %+v err=%v", other, err)
	}
	other, err = s.ListTasks(ctx, "user-2", api.TaskListQuery{Page: 1, PageSize: 20, TargetKind: "canvas", TargetID: "canvas-2"})
	if err != nil || other.Total != 0 || other.Items == nil || len(other.Items) != 0 {
		t.Fatalf("user-2 foreign target page = %+v err=%v", other, err)
	}

	cases := []struct {
		name  string
		query api.TaskListQuery
		want  []string
	}{
		{"status_failed", api.TaskListQuery{Status: "failed"}, []string{"c2"}},
		{"status_canceled", api.TaskListQuery{Status: "canceled"}, []string{"w1"}},
		{"status_running_none", api.TaskListQuery{Status: "running"}, []string{}},
		{"canvas_scope", api.TaskListQuery{TargetKind: "canvas", TargetID: "canvas-1"}, []string{"c2", "c1"}},
		{"target_kind_only", api.TaskListQuery{TargetKind: "canvas"}, []string{"c3", "c2", "c1"}},
		{"consumer_kind", api.TaskListQuery{ConsumerKind: "workbench"}, []string{"w1"}},
		{"task_type", api.TaskListQuery{Type: "canvas_image"}, []string{"c2", "c1"}},
		{"capability", api.TaskListQuery{Capability: "video"}, []string{"c3"}},
		{"logical_model", api.TaskListQuery{LogicalModelID: "model-2"}, []string{"c3"}},
		{"routed_model", api.TaskListQuery{Model: "mock-text"}, []string{"w1"}},
		{"keyword_prompt", api.TaskListQuery{Keyword: "prompt c1"}, []string{"c1"}},
		{"keyword_model", api.TaskListQuery{Keyword: "mock-video"}, []string{"c3"}},
		{"keyword_type", api.TaskListQuery{Keyword: "canvas_text"}, []string{"w1"}},
		{"keyword_target_id", api.TaskListQuery{Keyword: "canvas-1"}, []string{"c2", "c1"}},
		{"keyword_wildcard_escaped", api.TaskListQuery{Keyword: "c1%"}, []string{}},
		{"keyword_underscore_escaped", api.TaskListQuery{Keyword: "canvas_text_"}, []string{}},
		{"keyword_anded_status", api.TaskListQuery{Status: "failed", Keyword: "mock-image"}, []string{"c2"}},
		{"keyword_blank_is_no_filter", api.TaskListQuery{Keyword: "   "}, []string{"w1", "c3", "c2", "c1"}},
		{"anded_filters", api.TaskListQuery{
			Status: "failed", TargetKind: "canvas", TargetID: "canvas-1", ConsumerKind: "canvas",
			Type: "canvas_image", Capability: "image", LogicalModelID: "model-1", Model: "mock-image",
		}, []string{"c2"}},
		{"contradictory_filters", api.TaskListQuery{Status: "failed", TargetID: "canvas-2"}, []string{}},
		{"quoted_value_is_bound_not_sql", api.TaskListQuery{Model: "mock-image' OR '1'='1"}, []string{}},
		{"quoted_status_is_bound_not_sql", api.TaskListQuery{Status: "failed' --"}, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.query.Page, tc.query.PageSize = 1, 20
			got, err := s.ListTasks(ctx, "user-1", tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if got.Items == nil {
				t.Fatal("Items is nil")
			}
			if int(got.Total) != len(tc.want) || len(got.Items) != len(tc.want) {
				t.Fatalf("total=%d items=%d, want %d (%+v)", got.Total, len(got.Items), len(tc.want), got.Items)
			}
			for i, id := range tc.want {
				if got.Items[i].ID != id {
					t.Fatalf("item %d = %s, want %s", i, got.Items[i].ID, id)
				}
			}
		})
	}

	// Pagination boundaries: pages, max size and a page past the end.
	page, err = s.ListTasks(ctx, "user-1", api.TaskListQuery{Page: 1, PageSize: 2})
	if err != nil || page.Total != 4 || len(page.Items) != 2 || page.Items[0].ID != "w1" || page.Items[1].ID != "c3" ||
		page.Page != 1 || page.PageSize != 2 {
		t.Fatalf("page 1 = %+v err=%v", page, err)
	}
	page, err = s.ListTasks(ctx, "user-1", api.TaskListQuery{Page: 2, PageSize: 2})
	if err != nil || page.Total != 4 || len(page.Items) != 2 || page.Items[0].ID != "c2" || page.Items[1].ID != "c1" {
		t.Fatalf("page 2 = %+v err=%v", page, err)
	}
	page, err = s.ListTasks(ctx, "user-1", api.TaskListQuery{Page: 3, PageSize: 2})
	if err != nil || page.Total != 4 || page.Items == nil || len(page.Items) != 0 || page.Page != 3 {
		t.Fatalf("page past end = %+v err=%v", page, err)
	}
	page, err = s.ListTasks(ctx, "user-1", api.TaskListQuery{Page: 1, PageSize: api.MaxTaskPageSize})
	if err != nil || page.Total != 4 || len(page.Items) != 4 || page.PageSize != api.MaxTaskPageSize {
		t.Fatalf("max page size = %+v err=%v", page, err)
	}

	// Equal created_at ties break deterministically by id DESC.
	mustInsertControl(t, s, listDraft("tie-a", "user-3", "canvas", "canvas-9", "canvas", "image", "canvas_image", "model-1", "mock-image", base.Add(30*time.Second)))
	mustInsertControl(t, s, listDraft("tie-b", "user-3", "canvas", "canvas-9", "canvas", "image", "canvas_image", "model-1", "mock-image", base.Add(30*time.Second)))
	page, err = s.ListTasks(ctx, "user-3", api.TaskListQuery{Page: 1, PageSize: 10})
	if err != nil || len(page.Items) != 2 || page.Items[0].ID != "tie-b" || page.Items[1].ID != "tie-a" {
		t.Fatalf("tie order = %+v err=%v", page, err)
	}

	// Direct store calls must already be normalized; anything else fails closed.
	invalid := map[string]struct {
		userID string
		query  api.TaskListQuery
	}{
		"blank_user":        {"  ", api.TaskListQuery{Page: 1, PageSize: 20}},
		"unresolved_canvas": {"user-1", api.TaskListQuery{CanvasID: "canvas-1", Page: 1, PageSize: 20}},
		"zero_page":         {"user-1", api.TaskListQuery{Page: 0, PageSize: 20}},
		"zero_page_size":    {"user-1", api.TaskListQuery{Page: 1, PageSize: 0}},
		"negative_page":     {"user-1", api.TaskListQuery{Page: -1, PageSize: 20}},
		"page_size_too_big": {"user-1", api.TaskListQuery{Page: 1, PageSize: api.MaxTaskPageSize + 1}},
		"page_overflow":     {"user-1", api.TaskListQuery{Page: int(1) << 62, PageSize: 100}},
	}
	for name, tc := range invalid {
		t.Run(name, func(t *testing.T) {
			if _, err := s.ListTasks(ctx, tc.userID, tc.query); !errors.Is(err, api.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
}
