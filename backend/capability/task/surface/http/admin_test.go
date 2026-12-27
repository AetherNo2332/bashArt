package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/errclass"
)

func newAdminHandler(t *testing.T, fake *fakeTasks, actor string, actorErr error) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Tasks:      fake,
		UserID:     func(*http.Request) (string, bool) { return "user-1", true },
		AdminTasks: fake,
		AdminActor: func(*http.Request) (string, error) { return actor, actorErr },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func TestAdminTasksRoute_GatesOnAdministrator(t *testing.T) {
	cases := []struct {
		name     string
		actor    string
		actorErr error
	}{
		{"actor_error", "admin-1", errors.New("no admin session")},
		{"empty_actor", "", nil},
		{"blank_actor", "   ", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeTasks{}
			rec := serve(newAdminHandler(t, fake, tc.actor, tc.actorErr), http.MethodGet,
				"/admin/tasks?user_id=user-2", "")
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
			}
			if env := decodeError(t, rec); env.Code != "task.forbidden" {
				t.Fatalf("code = %q, want task.forbidden", env.Code)
			}
			if fake.adminCalls != 0 {
				t.Fatalf("administrator gate bypassed; reader called %d times", fake.adminCalls)
			}
		})
	}
}

func TestAdminTasksRoute_MethodNotAllowed(t *testing.T) {
	fake := &fakeTasks{}
	rec := serve(newAdminHandler(t, fake, "admin-1", nil), http.MethodPost,
		"/admin/tasks?user_id=user-2", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
		t.Fatalf("status=%d allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	if env := decodeError(t, rec); env.Code != "task.method" {
		t.Fatalf("code = %q", env.Code)
	}
	if fake.adminCalls != 0 {
		t.Fatal("non-GET request reached the reader")
	}
}

func TestAdminTasksRoute_InvalidRequests(t *testing.T) {
	cases := []struct {
		name   string
		target string
	}{
		{"missing_user_id", "/admin/tasks"},
		{"blank_user_id", "/admin/tasks?user_id=%20%20"},
		{"bad_status", "/admin/tasks?user_id=user-2&status=pending"},
		{"bad_page", "/admin/tasks?user_id=user-2&page=abc"},
		{"bad_page_size", "/admin/tasks?user_id=user-2&page_size=abc"},
		{"negative_page", "/admin/tasks?user_id=user-2&page=-1"},
		{"oversize_page_size", "/admin/tasks?user_id=user-2&page_size=101"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeTasks{}
			rec := serve(newAdminHandler(t, fake, "admin-1", nil), http.MethodGet, tc.target, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s status = %d, want 400 (body=%s)", tc.name, rec.Code, rec.Body.String())
			}
			if env := decodeError(t, rec); env.Code != "task.invalid_request" {
				t.Fatalf("%s code = %q, want task.invalid_request", tc.name, env.Code)
			}
			if fake.adminCalls != 0 {
				t.Fatalf("%s reached the reader", tc.name)
			}
		})
	}
}

func TestAdminTasksRoute_ForwardsPagedQuery(t *testing.T) {
	fake := &fakeTasks{adminPage: api.TaskListPage{
		Items: []api.TaskListItem{{
			ID: "task-1", Status: "failed", ConsumerKind: "canvas",
			TargetKind: "canvas", TargetID: "canvas-1", Resources: []api.TaskResource{},
		}},
		Total: 1, Page: 2, PageSize: 5,
	}}
	rec := serve(newAdminHandler(t, fake, "admin-1", nil), http.MethodGet,
		"/admin/tasks?user_id=user-2&status=failed&page=2&page_size=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("content-type = %q", got)
	}
	if fake.adminCalls != 1 || fake.adminUserID != "user-2" {
		t.Fatalf("reader calls=%d user=%q", fake.adminCalls, fake.adminUserID)
	}
	want := api.AdminTaskQuery{Status: "failed", Page: 2, PageSize: 5}
	if fake.adminQuery != want {
		t.Fatalf("query = %+v, want %+v", fake.adminQuery, want)
	}
	var page api.TaskListPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("response JSON: %v body=%s", err, rec.Body.String())
	}
	if page.Total != 1 || page.Page != 2 || page.PageSize != 5 || len(page.Items) != 1 ||
		page.Items[0].ID != "task-1" {
		t.Fatalf("response page = %+v", page)
	}
}

func TestAdminTasksRoute_EmptyPage(t *testing.T) {
	fake := &fakeTasks{adminPage: api.TaskListPage{
		Items: []api.TaskListItem{}, Total: 0, Page: 1, PageSize: api.DefaultTaskPageSize,
	}}
	rec := serve(newAdminHandler(t, fake, "admin-1", nil), http.MethodGet,
		"/admin/tasks?user_id=user-2", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if want := (api.AdminTaskQuery{}); fake.adminQuery != want {
		t.Fatalf("query = %+v, want %+v", fake.adminQuery, want)
	}
	var page api.TaskListPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	if page.Total != 0 || len(page.Items) != 0 || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty page = %+v body=%s", page, rec.Body.String())
	}
}

func TestAdminTasksRoute_ClassifiesStoreUnavailable(t *testing.T) {
	fake := &fakeTasks{adminErr: errclass.Wrap(errclass.ClassUnavailable, "task.store", "task admin list unavailable", errors.New("driver exploded"))}
	rec := serve(newAdminHandler(t, fake, "admin-1", nil), http.MethodGet,
		"/admin/tasks?user_id=user-2", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
	}
	env := decodeError(t, rec)
	if env.Code != "task.unavailable" {
		t.Fatalf("code = %q, want task.unavailable", env.Code)
	}
	if strings.Contains(env.Message, "driver exploded") {
		t.Fatalf("internal detail leaked: %q", env.Message)
	}
}
