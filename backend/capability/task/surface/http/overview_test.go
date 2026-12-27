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

func newOverviewHandler(t *testing.T, fake *fakeTasks, actor string, actorErr error) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Tasks:      fake,
		UserID:     func(*http.Request) (string, bool) { return "user-1", true },
		AdminTasks: fake,
		AdminActor: func(*http.Request) (string, error) { return actor, actorErr },
		Overview:   fake,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func TestOverviewCountsRoute_GatesOnAdministrator(t *testing.T) {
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
			rec := serve(newOverviewHandler(t, fake, tc.actor, tc.actorErr), http.MethodGet,
				"/admin/tasks/counts", "")
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
			}
			if env := decodeError(t, rec); env.Code != "task.forbidden" {
				t.Fatalf("code = %q, want task.forbidden", env.Code)
			}
			if fake.overviewCalls != 0 {
				t.Fatalf("administrator gate bypassed; reader called %d times", fake.overviewCalls)
			}
		})
	}
}

func TestOverviewCountsRoute_MethodNotAllowed(t *testing.T) {
	fake := &fakeTasks{}
	rec := serve(newOverviewHandler(t, fake, "admin-1", nil), http.MethodPost,
		"/admin/tasks/counts", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
		t.Fatalf("status=%d allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	if env := decodeError(t, rec); env.Code != "task.method" {
		t.Fatalf("code = %q", env.Code)
	}
	if fake.overviewCalls != 0 {
		t.Fatal("non-GET request reached the reader")
	}
}

func TestOverviewCountsRoute_ForwardsAndProjects(t *testing.T) {
	fake := &fakeTasks{overviewCounts: api.AdminTaskCounts{
		Total: 5, Queued: 1, Running: 1, Succeeded: 1, Failed: 1, Canceled: 1,
	}}
	rec := serve(newOverviewHandler(t, fake, "admin-1", nil), http.MethodGet,
		"/admin/tasks/counts", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("content-type = %q", got)
	}
	if fake.overviewCalls != 1 {
		t.Fatalf("reader calls = %d, want 1", fake.overviewCalls)
	}
	var counts api.AdminTaskCounts
	if err := json.Unmarshal(rec.Body.Bytes(), &counts); err != nil {
		t.Fatalf("response JSON: %v body=%s", err, rec.Body.String())
	}
	if counts != (api.AdminTaskCounts{Total: 5, Queued: 1, Running: 1, Succeeded: 1, Failed: 1, Canceled: 1}) {
		t.Fatalf("counts = %+v", counts)
	}
	body := rec.Body.String()
	for _, want := range []string{`"total":5`, `"queued":1`, `"running":1`, `"succeeded":1`, `"failed":1`, `"canceled":1`} {
		if !strings.Contains(body, want) {
			t.Fatalf("body = %s, want %s", body, want)
		}
	}
}

func TestOverviewQueueRoute_GatesOnAdministrator(t *testing.T) {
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
			rec := serve(newOverviewHandler(t, fake, tc.actor, tc.actorErr), http.MethodGet,
				"/admin/tasks/queue", "")
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
			}
			if env := decodeError(t, rec); env.Code != "task.forbidden" {
				t.Fatalf("code = %q, want task.forbidden", env.Code)
			}
			if fake.overviewCalls != 0 {
				t.Fatalf("administrator gate bypassed; reader called %d times", fake.overviewCalls)
			}
		})
	}
}

func TestOverviewQueueRoute_MethodNotAllowed(t *testing.T) {
	fake := &fakeTasks{}
	rec := serve(newOverviewHandler(t, fake, "admin-1", nil), http.MethodPost,
		"/admin/tasks/queue", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
		t.Fatalf("status=%d allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	if env := decodeError(t, rec); env.Code != "task.method" {
		t.Fatalf("code = %q", env.Code)
	}
	if fake.overviewCalls != 0 {
		t.Fatal("non-GET request reached the reader")
	}
}

func TestOverviewQueueRoute_InvalidRequests(t *testing.T) {
	cases := []struct {
		name   string
		target string
	}{
		{"bad_page", "/admin/tasks/queue?page=abc"},
		{"bad_page_size", "/admin/tasks/queue?page_size=abc"},
		{"negative_page", "/admin/tasks/queue?page=-1"},
		{"negative_page_size", "/admin/tasks/queue?page_size=-1"},
		{"oversize_page_size", "/admin/tasks/queue?page_size=101"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeTasks{}
			rec := serve(newOverviewHandler(t, fake, "admin-1", nil), http.MethodGet, tc.target, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s status = %d, want 400 (body=%s)", tc.name, rec.Code, rec.Body.String())
			}
			if env := decodeError(t, rec); env.Code != "task.invalid_request" {
				t.Fatalf("%s code = %q, want task.invalid_request", tc.name, env.Code)
			}
			if fake.overviewCalls != 0 {
				t.Fatalf("%s reached the reader", tc.name)
			}
		})
	}
}

func TestOverviewQueueRoute_ForwardsPagedQuery(t *testing.T) {
	fake := &fakeTasks{overviewQueue: api.TaskListPage{
		Items: []api.TaskListItem{{
			ID: "task-1", Status: "running", ConsumerKind: "canvas",
			TargetKind: "canvas", TargetID: "canvas-1", Resources: []api.TaskResource{},
		}},
		Total: 2, Page: 2, PageSize: 5,
	}}
	rec := serve(newOverviewHandler(t, fake, "admin-1", nil), http.MethodGet,
		"/admin/tasks/queue?page=2&page_size=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.overviewCalls != 1 {
		t.Fatalf("reader calls = %d, want 1", fake.overviewCalls)
	}
	wantQuery := api.AdminQueueQuery{Page: 2, PageSize: 5}
	if fake.overviewQuery != wantQuery {
		t.Fatalf("query = %+v, want %+v", fake.overviewQuery, wantQuery)
	}
	var page api.TaskListPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("response JSON: %v body=%s", err, rec.Body.String())
	}
	if page.Total != 2 || page.Page != 2 || page.PageSize != 5 || len(page.Items) != 1 ||
		page.Items[0].ID != "task-1" {
		t.Fatalf("response page = %+v", page)
	}
}

func TestOverviewQueueRoute_DefaultPagination(t *testing.T) {
	fake := &fakeTasks{overviewQueue: api.TaskListPage{
		Items: []api.TaskListItem{}, Total: 0, Page: 1, PageSize: api.DefaultTaskPageSize,
	}}
	rec := serve(newOverviewHandler(t, fake, "admin-1", nil), http.MethodGet,
		"/admin/tasks/queue", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if want := (api.AdminQueueQuery{}); fake.overviewQuery != want {
		t.Fatalf("query = %+v, want %+v", fake.overviewQuery, want)
	}
	var page api.TaskListPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	if page.Total != 0 || len(page.Items) != 0 || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty page = %+v body=%s", page, rec.Body.String())
	}
}

func TestOverviewRoutes_NilPortFailsClosed(t *testing.T) {
	fake := &fakeTasks{}
	handler, err := New(Deps{
		Tasks:      fake,
		UserID:     func(*http.Request) (string, bool) { return "user-1", true },
		AdminTasks: fake,
		AdminActor: func(*http.Request) (string, error) { return "admin-1", nil },
		// Overview intentionally omitted: the optional read port is not wired.
	})
	if err != nil {
		t.Fatalf("New without Overview: %v", err)
	}
	for _, target := range []string{"/admin/tasks/counts", "/admin/tasks/queue"} {
		rec := serve(handler, http.MethodGet, target, "")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d, want 503 (body=%s)", target, rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "task.unavailable" {
			t.Fatalf("%s code = %q, want task.unavailable", target, env.Code)
		}
	}
	if fake.overviewCalls != 0 {
		t.Fatalf("nil-port request reached the reader %d times", fake.overviewCalls)
	}
	// A non-admin is refused by the gate before the nil-port 503.
	denied, err := New(Deps{
		Tasks:      fake,
		UserID:     func(*http.Request) (string, bool) { return "user-1", true },
		AdminTasks: fake,
		AdminActor: func(*http.Request) (string, error) { return "", nil },
	})
	if err != nil {
		t.Fatalf("New denied: %v", err)
	}
	rec := serve(denied, http.MethodGet, "/admin/tasks/counts", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("nil-port non-admin status = %d, want 403", rec.Code)
	}
}

func TestOverviewCountsRoute_ClassifiesUnavailable(t *testing.T) {
	fake := &fakeTasks{overviewCountErr: errclass.Wrap(errclass.ClassUnavailable, "task.store", "task overview unavailable", errors.New("driver exploded"))}
	rec := serve(newOverviewHandler(t, fake, "admin-1", nil), http.MethodGet,
		"/admin/tasks/counts", "")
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

func TestOverviewQueueRoute_ClassifiesInvalid(t *testing.T) {
	fake := &fakeTasks{overviewQueueErr: api.ErrInvalid}
	rec := serve(newOverviewHandler(t, fake, "admin-1", nil), http.MethodGet,
		"/admin/tasks/queue", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
	if env := decodeError(t, rec); env.Code != "task.invalid" {
		t.Fatalf("code = %q, want task.invalid", env.Code)
	}
}
