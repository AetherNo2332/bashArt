package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/task/api"
)

type fakeTasks struct {
	listCalls     int
	lastCaller    api.Principal
	lastQuery     api.TaskListQuery
	listPage      api.TaskListPage
	listErr       error
	snapshotCall  int
	snapshotID    string
	snapshot      api.TaskSnapshot
	snapshotErr   error
	logsCalls     int
	logsID        string
	logsQuery     api.TaskLogQuery
	logsPage      api.TaskLogPage
	logsErr       error
	providerCalls int
	providerID    string
	provider      api.ProviderQuery
	providerErr   error
	cancelCalls   int
	cancelID      string
	cancelReason  string
	cancelHandle  api.Handle
	cancelErr     error
	retryCalls    int
	retryID       string
	retryAuth     api.RetryAuthorization
	retryErr      error
	adminCalls    int
	adminUserID   string
	adminQuery    api.AdminTaskQuery
	adminPage     api.TaskListPage
	adminErr      error
	requeueCalls  int
	requeueReq    api.RequeueRequest
	requeueResult api.RequeueResult
	requeueErr    error
	attemptsCalls int
	attemptsID    string
	attempts      []api.AttemptRecord
	attemptsErr   error
}

func (f *fakeTasks) ListTasks(_ context.Context, principal api.Principal, query api.TaskListQuery) (api.TaskListPage, error) {
	f.listCalls++
	f.lastCaller = principal
	f.lastQuery = query
	return f.listPage, f.listErr
}

func (f *fakeTasks) Snapshot(_ context.Context, principal api.Principal, taskID string) (api.TaskSnapshot, error) {
	f.snapshotCall++
	f.lastCaller = principal
	f.snapshotID = taskID
	return f.snapshot, f.snapshotErr
}

func (f *fakeTasks) TaskLogs(_ context.Context, principal api.Principal, taskID string, query api.TaskLogQuery) (api.TaskLogPage, error) {
	f.logsCalls++
	f.lastCaller = principal
	f.logsID = taskID
	f.logsQuery = query
	return f.logsPage, f.logsErr
}

func (f *fakeTasks) ProviderQuery(_ context.Context, principal api.Principal, taskID string) (api.ProviderQuery, error) {
	f.providerCalls++
	f.lastCaller = principal
	f.providerID = taskID
	return f.provider, f.providerErr
}

func (f *fakeTasks) CancelTask(_ context.Context, principal api.Principal, taskID, reason string) (api.Handle, error) {
	f.cancelCalls++
	f.lastCaller = principal
	f.cancelID = taskID
	f.cancelReason = reason
	return f.cancelHandle, f.cancelErr
}

func (f *fakeTasks) RetryTask(_ context.Context, principal api.Principal, taskID string) (api.RetryAuthorization, error) {
	f.retryCalls++
	f.lastCaller = principal
	f.retryID = taskID
	return f.retryAuth, f.retryErr
}

func (f *fakeTasks) AdminUserTasks(_ context.Context, userID string, query api.AdminTaskQuery) (api.TaskListPage, error) {
	f.adminCalls++
	f.adminUserID = userID
	f.adminQuery = query
	return f.adminPage, f.adminErr
}

func (f *fakeTasks) RequeueTask(_ context.Context, principal api.Principal, req api.RequeueRequest) (api.RequeueResult, error) {
	f.requeueCalls++
	f.lastCaller = principal
	f.requeueReq = req
	return f.requeueResult, f.requeueErr
}

func (f *fakeTasks) ListAttempts(_ context.Context, principal api.Principal, taskID string) ([]api.AttemptRecord, error) {
	f.attemptsCalls++
	f.lastCaller = principal
	f.attemptsID = taskID
	return f.attempts, f.attemptsErr
}

func (f *fakeTasks) calls() int {
	return f.listCalls + f.snapshotCall + f.logsCalls + f.providerCalls + f.cancelCalls + f.retryCalls + f.adminCalls + f.requeueCalls + f.attemptsCalls
}

func newTestHandler(t *testing.T, fake *fakeTasks, caller string) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Tasks: fake,
		UserID: func(*http.Request) (string, bool) {
			if caller == "" {
				return "", false
			}
			return caller, true
		},
		AdminTasks: fake,
		AdminActor: func(*http.Request) (string, error) { return "admin-1", nil },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func serve(h *Handler, method, target, body string) *httptest.ResponseRecorder {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type errorEnvelope struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorEnvelope {
	t.Helper()
	var envelope errorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("error body is not JSON: %v (body=%q)", err, rec.Body.String())
	}
	return envelope
}

func TestNew_RequiresEveryDependency(t *testing.T) {
	fake := &fakeTasks{}
	userID := func(*http.Request) (string, bool) { return "u1", true }
	adminActor := func(*http.Request) (string, error) { return "admin-1", nil }
	if _, err := New(Deps{}); err == nil {
		t.Fatal("New accepted an empty Deps")
	}
	if _, err := New(Deps{Tasks: fake, UserID: userID, AdminTasks: fake}); err == nil {
		t.Fatal("New accepted a nil AdminActor")
	}
	if _, err := New(Deps{Tasks: fake, UserID: userID, AdminActor: adminActor}); err == nil {
		t.Fatal("New accepted a nil AdminTasks")
	}
	if _, err := New(Deps{Tasks: fake, AdminTasks: fake, AdminActor: adminActor}); err == nil {
		t.Fatal("New accepted a nil UserID resolver")
	}
	if _, err := New(Deps{UserID: userID, AdminTasks: fake, AdminActor: adminActor}); err == nil {
		t.Fatal("New accepted nil Tasks")
	}
	if _, err := New(Deps{Tasks: fake, UserID: userID, AdminTasks: fake, AdminActor: adminActor}); err != nil {
		t.Fatalf("valid Deps rejected: %v", err)
	}
}

func TestRoutesAuthenticateBeforeServiceAndMethod(t *testing.T) {
	requests := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/tasks"},
		{http.MethodGet, "/api/tasks/task-1"},
		{http.MethodGet, "/api/tasks/task-1/logs"},
		{http.MethodGet, "/api/tasks/task-1/provider-query"},
		{http.MethodPost, "/api/tasks/task-1/cancel"},
		{http.MethodPost, "/api/tasks/task-1/retry"},
		{http.MethodPost, "/api/tasks/task-1/requeue"},
		{http.MethodGet, "/api/tasks/task-1/attempts"},
		{http.MethodDelete, "/api/tasks"},
		{http.MethodGet, "/api/tasks/task-1/cancel"},
		{http.MethodPost, "/api/tasks/task-1/logs"},
		{http.MethodPost, "/api/tasks/task-1/provider-query"},
	}
	for _, tc := range requests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			fake := &fakeTasks{}
			rec := serve(newTestHandler(t, fake, ""), tc.method, tc.path, "")
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
			}
			if env := decodeError(t, rec); env.Code != "task.unauthenticated" {
				t.Fatalf("code = %q", env.Code)
			}
			if fake.calls() != 0 {
				t.Fatalf("unauthenticated request reached the service %d times", fake.calls())
			}
		})
	}
	// A resolver that reports ok with only whitespace is still unauthenticated.
	fake := &fakeTasks{}
	handler, err := New(Deps{Tasks: fake, UserID: func(*http.Request) (string, bool) { return "   ", true },
		AdminTasks: fake, AdminActor: func(*http.Request) (string, error) { return "admin-1", nil }})
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(handler, http.MethodGet, "/api/tasks", "")
	if rec.Code != http.StatusUnauthorized || fake.calls() != 0 {
		t.Fatalf("blank caller status=%d calls=%d", rec.Code, fake.calls())
	}
}

func TestListRouteForwardsSessionAndFilters(t *testing.T) {
	fake := &fakeTasks{listPage: api.TaskListPage{
		Items: []api.TaskListItem{{
			ID: "task-1", Type: "canvas_image", Capability: "image", ConsumerKind: "canvas",
			TargetKind: "canvas", TargetID: "canvas-1", LogicalModelID: "model-1", Model: "mock-image",
			Status: "failed", Stage: "failed", AuthorizedMicrocredits: 1000, Resources: []api.Resource{},
		}},
		Total: 1, Page: 2, PageSize: 5,
	}}
	handler := newTestHandler(t, fake, "user-1")
	rec := serve(handler, http.MethodGet,
		"/api/tasks?status=failed&canvas_id=canvas-1&target_kind=canvas&target_id=canvas-1&consumer_kind=canvas&type=canvas_image&capability=image&logical_model_id=model-1&model=mock-image&page=2&page_size=5&user_id=user-2&owner_kind=admin", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("content-type = %q", got)
	}
	if fake.listCalls != 1 {
		t.Fatalf("ListTasks calls = %d", fake.listCalls)
	}
	if fake.lastCaller.UserID != "user-1" || fake.lastCaller.OwnerKind != "user" ||
		fake.lastCaller.Actor != "" || len(fake.lastCaller.Capabilities) != 0 {
		t.Fatalf("principal = %+v", fake.lastCaller)
	}
	want := api.TaskListQuery{
		Status: "failed", CanvasID: "canvas-1", TargetKind: "canvas", TargetID: "canvas-1",
		ConsumerKind: "canvas", Type: "canvas_image", Capability: "image",
		LogicalModelID: "model-1", Model: "mock-image", Page: 2, PageSize: 5,
	}
	if fake.lastQuery != want {
		t.Fatalf("query = %+v, want %+v", fake.lastQuery, want)
	}
	var page api.TaskListPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("response JSON: %v body=%s", err, rec.Body.String())
	}
	if page.Total != 1 || page.Page != 2 || page.PageSize != 5 || len(page.Items) != 1 ||
		page.Items[0].ID != "task-1" || page.Items[0].Resources == nil {
		t.Fatalf("response page = %+v", page)
	}

	// Omitted paging stays zero here so the capability applies its single
	// default rule; the surface never clamps or invents a page range.
	fake2 := &fakeTasks{listPage: api.TaskListPage{Items: []api.TaskListItem{}, Total: 0, Page: 1, PageSize: api.DefaultTaskPageSize}}
	rec = serve(newTestHandler(t, fake2, "user-1"), http.MethodGet, "/api/tasks", "")
	if rec.Code != http.StatusOK || fake2.lastQuery.Page != 0 || fake2.lastQuery.PageSize != 0 {
		t.Fatalf("default paging status=%d query=%+v", rec.Code, fake2.lastQuery)
	}
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty page body = %s", rec.Body.String())
	}
}

func TestListRouteRejectsNonIntegerPagingBeforeService(t *testing.T) {
	cases := []struct {
		path string
		code string
	}{
		{"/api/tasks?page=abc", "task.page"},
		{"/api/tasks?page_size=abc", "task.page_size"},
		{"/api/tasks?page=1.5", "task.page"},
	}
	for _, tc := range cases {
		fake := &fakeTasks{}
		rec := serve(newTestHandler(t, fake, "user-1"), http.MethodGet, tc.path, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400", tc.path, rec.Code)
		}
		if env := decodeError(t, rec); env.Code != tc.code {
			t.Fatalf("%s code = %q, want %q", tc.path, env.Code, tc.code)
		}
		if fake.calls() != 0 {
			t.Fatalf("%s reached service", tc.path)
		}
	}
}

func TestListRouteMethodNotAllowed(t *testing.T) {
	fake := &fakeTasks{}
	rec := serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
		t.Fatalf("status=%d allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	if env := decodeError(t, rec); env.Code != "task.method" {
		t.Fatalf("code = %q", env.Code)
	}
	if fake.calls() != 0 {
		t.Fatal("method mismatch reached service")
	}
}

func TestListRouteErrorClassification(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrInvalid, http.StatusBadRequest, "task.invalid"},
		{api.ErrDenied, http.StatusForbidden, "task.forbidden"},
		{api.ErrNotFound, http.StatusNotFound, "task.not_found"},
		{api.ErrConflict, http.StatusConflict, "task.conflict"},
		{api.ErrBillingUnavailable, http.StatusServiceUnavailable, "task.billing_unavailable"},
		{errors.New("driver exploded"), http.StatusInternalServerError, "task.internal"},
	}
	for _, tc := range cases {
		fake := &fakeTasks{listErr: tc.err}
		rec := serve(newTestHandler(t, fake, "user-1"), http.MethodGet, "/api/tasks", "")
		if rec.Code != tc.status {
			t.Fatalf("err %v status = %d, want %d", tc.err, rec.Code, tc.status)
		}
		env := decodeError(t, rec)
		if env.Code != tc.code {
			t.Fatalf("err %v code = %q, want %q", tc.err, env.Code, tc.code)
		}
		if strings.Contains(env.Message, "driver exploded") {
			t.Fatalf("internal error text leaked to the wire: %q", env.Message)
		}
	}
}

// The per-account active task ceiling is a client-visible refusal, not an
// internal failure: it maps into the same 409 family as the charge ceiling and
// its generic message never leaks the current count or the limit value.
func TestActiveTaskLimitExceededClassification(t *testing.T) {
	fake := &fakeTasks{listErr: api.ErrActiveTaskLimitExceeded}
	rec := serve(newTestHandler(t, fake, "user-1"), http.MethodGet, "/api/tasks", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
	env := decodeError(t, rec)
	if env.Code != "task.active_task_limit_exceeded" {
		t.Fatalf("code = %q", env.Code)
	}
	if strings.Contains(env.Message, "limit of") {
		t.Fatalf("internal limit detail leaked to the wire: %q", env.Message)
	}
}

func TestDetailRouteReturnsOwnerSnapshot(t *testing.T) {
	fake := &fakeTasks{snapshot: api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_image",
		Execution: api.Execution{Status: "failed", Stage: "failed", Error: "upstream error"},
		Billing:   api.Billing{OrderID: "order-1", Status: "reserved", Amount: 1000},
		Resources: []api.Resource{{ID: "res-1", Kind: "image"}},
	}}
	handler := newTestHandler(t, fake, "user-1")
	for _, path := range []string{"/api/tasks/task-1", "/api/tasks/task-1/"} {
		fake.snapshotCall = 0
		rec := serve(handler, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d body=%s", path, rec.Code, rec.Body.String())
		}
		if fake.snapshotCall != 1 || fake.snapshotID != "task-1" || fake.lastCaller.UserID != "user-1" || fake.lastCaller.OwnerKind != "user" {
			t.Fatalf("%s call = %d task=%q principal=%+v", path, fake.snapshotCall, fake.snapshotID, fake.lastCaller)
		}
		var snap api.TaskSnapshot
		if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
			t.Fatalf("response JSON: %v", err)
		}
		if snap.ID != "task-1" || snap.Execution.Status != "failed" || snap.Billing.Amount != 1000 || len(snap.Resources) != 1 {
			t.Fatalf("response snapshot = %+v", snap)
		}
	}
}

func TestDetailRouteDoesNotLeakExistence(t *testing.T) {
	// A missing task and an unauthorized read answer the exact same bytes.
	var bodies []string
	for _, err := range []error{api.ErrNotFound, api.ErrDenied} {
		fake := &fakeTasks{snapshotErr: err}
		rec := serve(newTestHandler(t, fake, "user-2"), http.MethodGet, "/api/tasks/task-1", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%v status = %d, want 404", err, rec.Code)
		}
		bodies = append(bodies, rec.Body.String())
		env := decodeError(t, rec)
		if env.Code != "task.not_found" || env.Message != "task was not found" {
			t.Fatalf("error envelope = %+v", env)
		}
	}
	if len(bodies) != 2 || bodies[0] != bodies[1] {
		t.Fatalf("missing/denied bodies differ: %q", bodies)
	}

	cases := []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrInvalid, http.StatusBadRequest, "task.invalid"},
		{api.ErrConflict, http.StatusConflict, "task.conflict"},
		{api.ErrBillingUnavailable, http.StatusServiceUnavailable, "task.billing_unavailable"},
		{errors.New("boom"), http.StatusInternalServerError, "task.internal"},
	}
	for _, tc := range cases {
		fake := &fakeTasks{snapshotErr: tc.err}
		rec := serve(newTestHandler(t, fake, "user-1"), http.MethodGet, "/api/tasks/task-1", "")
		if rec.Code != tc.status {
			t.Fatalf("err %v status = %d, want %d", tc.err, rec.Code, tc.status)
		}
		if env := decodeError(t, rec); env.Code != tc.code {
			t.Fatalf("err %v code = %q, want %q", tc.err, env.Code, tc.code)
		}
	}
}

func TestDetailRouteMethodAndUnknownRoutes(t *testing.T) {
	fake := &fakeTasks{snapshot: api.TaskSnapshot{ID: "task-1"}}
	rec := serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" || fake.calls() != 0 {
		t.Fatalf("detail POST status=%d allow=%q calls=%d", rec.Code, rec.Header().Get("Allow"), fake.calls())
	}
	if env := decodeError(t, rec); env.Code != "task.method" {
		t.Fatalf("code = %q", env.Code)
	}

	unknown := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/tasks//"},
		{http.MethodGet, "/api/tasks/task-1/extra"},
		{http.MethodGet, "/api/tasks/task-1/extra/more"},
		{http.MethodPost, "/api/tasks/task-1/unknown"},
		{http.MethodGet, "/api/task"},
		{http.MethodGet, "/tasks"},
		{http.MethodGet, "/api/tasks/%20"},
	}
	for _, tc := range unknown {
		fake := &fakeTasks{}
		rec := serve(newTestHandler(t, fake, "user-1"), tc.method, tc.path, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s status = %d, want 404", tc.method, tc.path, rec.Code)
		}
		if env := decodeError(t, rec); env.Code != "task.route" {
			t.Fatalf("%s %s code = %q", tc.method, tc.path, env.Code)
		}
		if fake.calls() != 0 {
			t.Fatalf("%s %s reached service", tc.method, tc.path)
		}
	}
}

func TestCancelRouteForwardsAuthorizedCallAndBody(t *testing.T) {
	fake := &fakeTasks{cancelHandle: api.Handle{
		TaskID: "task-1", OrderID: "order-1", Status: "running", CancelRequested: true,
		ProviderCancelStatus: "requested",
	}}
	handler := newTestHandler(t, fake, "user-1")
	rec := serve(handler, http.MethodPost, "/api/tasks/task-1/cancel", `{"reason":"  owner changed mind  "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.cancelCalls != 1 || fake.cancelID != "task-1" || fake.cancelReason != "  owner changed mind  " ||
		fake.lastCaller.UserID != "user-1" || fake.lastCaller.OwnerKind != "user" {
		t.Fatalf("cancel call = calls %d id %q reason %q principal %+v", fake.cancelCalls, fake.cancelID, fake.cancelReason, fake.lastCaller)
	}
	var handle api.Handle
	if err := json.Unmarshal(rec.Body.Bytes(), &handle); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	if handle.TaskID != "task-1" || handle.Status != "running" || !handle.CancelRequested || handle.ProviderCancelStatus != "requested" {
		t.Fatalf("handle = %+v", handle)
	}

	// The body is optional: empty, {} and trailing slash are all accepted.
	for _, body := range []string{"", "{}", `{"reason":""}`} {
		fake.cancelCalls = 0
		fake.cancelReason = "stale"
		rec = serve(handler, http.MethodPost, "/api/tasks/task-1/cancel/", body)
		if rec.Code != http.StatusOK || fake.cancelCalls != 1 || fake.cancelReason != "" {
			t.Fatalf("body %q status=%d calls=%d reason=%q", body, rec.Code, fake.cancelCalls, fake.cancelReason)
		}
	}

	// Idempotent replay from the capability is a normal 200 with replayed=true.
	fake.cancelHandle = api.Handle{TaskID: "task-1", OrderID: "order-1", Status: "canceled", Replayed: true, CancelRequested: true}
	rec = serve(handler, http.MethodPost, "/api/tasks/task-1/cancel", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"replayed":true`) {
		t.Fatalf("replay status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCancelRouteRejectsInvalidBodiesBeforeService(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		status int
		code   string
	}{
		{"unknown_field", `{"reason":"x","user_id":"user-2"}`, http.StatusBadRequest, "task.body"},
		{"owner_field", `{"reason":"x","owner_kind":"admin"}`, http.StatusBadRequest, "task.body"},
		{"trailing_json", `{"reason":"x"} {"reason":"y"}`, http.StatusBadRequest, "task.body"},
		{"malformed", `{`, http.StatusBadRequest, "task.body"},
		{"wrong_type", `{"reason":42}`, http.StatusBadRequest, "task.body"},
		{"too_large", `{"reason":"` + strings.Repeat("a", maxJSONBody+16) + `"}`, http.StatusRequestEntityTooLarge, "task.body_too_large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeTasks{}
			rec := serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1/cancel", tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.status, rec.Body.String())
			}
			if env := decodeError(t, rec); env.Code != tc.code {
				t.Fatalf("code = %q, want %q", env.Code, tc.code)
			}
			if fake.calls() != 0 {
				t.Fatalf("invalid body reached service %d times", fake.calls())
			}
		})
	}
}

func TestCancelRouteErrorClassification(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrInvalid, http.StatusBadRequest, "task.invalid"},
		{api.ErrDenied, http.StatusForbidden, "task.forbidden"},
		{api.ErrNotFound, http.StatusNotFound, "task.not_found"},
		{api.ErrConflict, http.StatusConflict, "task.conflict"},
		{api.ErrBillingUnavailable, http.StatusServiceUnavailable, "task.billing_unavailable"},
		{api.ErrRetryCapUnavailable, http.StatusConflict, "task.retry_cap_unavailable"},
		{api.ErrMediaRecoveryRefunded, http.StatusConflict, "task.media_recovery_refunded"},
		{api.ErrChargeLimitExceeded, http.StatusConflict, "task.charge_limit_exceeded"},
		{errors.New("boom"), http.StatusInternalServerError, "task.internal"},
	}
	for _, tc := range cases {
		fake := &fakeTasks{cancelErr: tc.err}
		rec := serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1/cancel", "")
		if rec.Code != tc.status {
			t.Fatalf("err %v status = %d, want %d", tc.err, rec.Code, tc.status)
		}
		env := decodeError(t, rec)
		if env.Code != tc.code {
			t.Fatalf("err %v code = %q, want %q", tc.err, env.Code, tc.code)
		}
		if strings.Contains(env.Message, "boom") {
			t.Fatalf("internal error text leaked: %q", env.Message)
		}
	}
	// Method enforcement happens after authentication and before the body.
	fake := &fakeTasks{}
	rec := serve(newTestHandler(t, fake, "user-1"), http.MethodGet, "/api/tasks/task-1/cancel", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" || fake.calls() != 0 {
		t.Fatalf("cancel GET status=%d allow=%q calls=%d", rec.Code, rec.Header().Get("Allow"), fake.calls())
	}
}

func TestRetryRouteForwardsGateAndReturnsAuthorization(t *testing.T) {
	fake := &fakeTasks{retryAuth: api.RetryAuthorization{
		TaskID: "task-1", OrderID: "order-1", Status: "failed", MaxChargeMicrocredits: 1000,
	}}
	rec := serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1/retry", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.retryCalls != 1 || fake.retryID != "task-1" || fake.lastCaller.UserID != "user-1" || fake.lastCaller.OwnerKind != "user" {
		t.Fatalf("retry call = calls %d id %q principal %+v", fake.retryCalls, fake.retryID, fake.lastCaller)
	}
	var auth api.RetryAuthorization
	if err := json.Unmarshal(rec.Body.Bytes(), &auth); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	if auth.TaskID != "task-1" || auth.OrderID != "order-1" || auth.Status != "failed" || auth.MaxChargeMicrocredits != 1000 {
		t.Fatalf("authorization = %+v", auth)
	}

	// Trailing slash is accepted, and the route takes no body: no client field
	// can raise the authorized charge.
	fake.retryCalls = 0
	rec = serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1/retry/", `{"max_charge_microcredits":999999}`)
	if rec.Code != http.StatusOK || fake.retryCalls != 1 {
		t.Fatalf("retry with body status=%d calls=%d", rec.Code, fake.retryCalls)
	}
}

func TestRetryRouteErrorClassificationAndMethod(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrInvalid, http.StatusBadRequest, "task.invalid"},
		{api.ErrDenied, http.StatusForbidden, "task.forbidden"},
		{api.ErrNotFound, http.StatusNotFound, "task.not_found"},
		{api.ErrConflict, http.StatusConflict, "task.conflict"},
		{api.ErrRetryCapUnavailable, http.StatusConflict, "task.retry_cap_unavailable"},
		{api.ErrMediaRecoveryRefunded, http.StatusConflict, "task.media_recovery_refunded"},
		{api.ErrChargeLimitExceeded, http.StatusConflict, "task.charge_limit_exceeded"},
		{api.ErrBillingUnavailable, http.StatusServiceUnavailable, "task.billing_unavailable"},
		{errors.New("boom"), http.StatusInternalServerError, "task.internal"},
	}
	for _, tc := range cases {
		fake := &fakeTasks{retryErr: tc.err}
		rec := serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1/retry", "")
		if rec.Code != tc.status {
			t.Fatalf("err %v status = %d, want %d", tc.err, rec.Code, tc.status)
		}
		env := decodeError(t, rec)
		if env.Code != tc.code {
			t.Fatalf("err %v code = %q, want %q", tc.err, env.Code, tc.code)
		}
		if strings.Contains(env.Message, "boom") {
			t.Fatalf("internal error text leaked: %q", env.Message)
		}
	}
	fake := &fakeTasks{}
	rec := serve(newTestHandler(t, fake, "user-1"), http.MethodGet, "/api/tasks/task-1/retry", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" || fake.calls() != 0 {
		t.Fatalf("retry GET status=%d allow=%q calls=%d", rec.Code, rec.Header().Get("Allow"), fake.calls())
	}
	if env := decodeError(t, rec); env.Code != "task.method" {
		t.Fatalf("code = %q", env.Code)
	}
}

func TestLogsRouteReturnsOwnerScopedPagedLogs(t *testing.T) {
	fake := &fakeTasks{logsPage: api.TaskLogPage{
		Items: []api.TaskLogEntry{{
			ID: "log-1", Level: "error", Message: "provider timeout",
			Payload: json.RawMessage(`{"attempt":1}`),
		}},
		Total: 3, Page: 2, PageSize: 5,
	}}
	handler := newTestHandler(t, fake, "user-1")
	rec := serve(handler, http.MethodGet, "/api/tasks/task-1/logs?page=2&page_size=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.logsCalls != 1 || fake.logsID != "task-1" ||
		fake.lastCaller.UserID != "user-1" || fake.lastCaller.OwnerKind != "user" {
		t.Fatalf("logs call = calls %d id %q principal %+v", fake.logsCalls, fake.logsID, fake.lastCaller)
	}
	if fake.logsQuery != (api.TaskLogQuery{Page: 2, PageSize: 5}) {
		t.Fatalf("logs query = %+v", fake.logsQuery)
	}
	var page api.TaskLogPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("response JSON: %v body=%s", err, rec.Body.String())
	}
	if page.Total != 3 || page.Page != 2 || page.PageSize != 5 || len(page.Items) != 1 ||
		page.Items[0].ID != "log-1" || page.Items[0].Level != "error" ||
		page.Items[0].Message != "provider timeout" || string(page.Items[0].Payload) != `{"attempt":1}` {
		t.Fatalf("logs page = %+v", page)
	}

	// Trailing slash is accepted and omitted paging stays zero so the
	// capability applies its single default rule.
	fake.logsCalls = 0
	fake.logsQuery = api.TaskLogQuery{Page: 9, PageSize: 9}
	rec = serve(handler, http.MethodGet, "/api/tasks/task-1/logs/", "")
	if rec.Code != http.StatusOK || fake.logsCalls != 1 || fake.logsQuery != (api.TaskLogQuery{}) {
		t.Fatalf("default logs paging status=%d calls=%d query=%+v", rec.Code, fake.logsCalls, fake.logsQuery)
	}
}

func TestLogsRouteRejectsInvalidPagingBeforeService(t *testing.T) {
	cases := []struct {
		path string
		code string
	}{
		{"/api/tasks/task-1/logs?page=abc", "task.page"},
		{"/api/tasks/task-1/logs?page_size=abc", "task.page_size"},
		{"/api/tasks/task-1/logs?page=1.5", "task.page"},
	}
	for _, tc := range cases {
		fake := &fakeTasks{}
		rec := serve(newTestHandler(t, fake, "user-1"), http.MethodGet, tc.path, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400 body=%s", tc.path, rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != tc.code {
			t.Fatalf("%s code = %q, want %q", tc.path, env.Code, tc.code)
		}
		if fake.calls() != 0 {
			t.Fatalf("%s reached service", tc.path)
		}
	}
}

func TestLogsRouteDoesNotLeakExistenceAndClassifiesErrors(t *testing.T) {
	// A foreign task (ErrNotFound from the capability) and a denied one answer
	// the exact same not-found bytes as the detail read.
	var bodies []string
	for _, err := range []error{api.ErrNotFound, api.ErrDenied} {
		fake := &fakeTasks{logsErr: err}
		rec := serve(newTestHandler(t, fake, "user-2"), http.MethodGet, "/api/tasks/task-1/logs", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%v status = %d, want 404", err, rec.Code)
		}
		bodies = append(bodies, rec.Body.String())
		if env := decodeError(t, rec); env.Code != "task.not_found" || env.Message != "task was not found" {
			t.Fatalf("logs not-found envelope = %+v", env)
		}
	}
	if len(bodies) != 2 || bodies[0] != bodies[1] {
		t.Fatalf("missing/denied log bodies differ: %q", bodies)
	}
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrInvalid, http.StatusBadRequest, "task.invalid"},
		{errors.New("database exploded"), http.StatusInternalServerError, "task.internal"},
	}
	for _, tc := range cases {
		fake := &fakeTasks{logsErr: tc.err}
		rec := serve(newTestHandler(t, fake, "user-1"), http.MethodGet, "/api/tasks/task-1/logs", "")
		if rec.Code != tc.status {
			t.Fatalf("err %v status = %d, want %d", tc.err, rec.Code, tc.status)
		}
		env := decodeError(t, rec)
		if env.Code != tc.code {
			t.Fatalf("err %v code = %q, want %q", tc.err, env.Code, tc.code)
		}
		if strings.Contains(env.Message, "database exploded") {
			t.Fatalf("log storage detail leaked: %q", env.Message)
		}
	}
	fake := &fakeTasks{}
	rec := serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1/logs", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" || fake.calls() != 0 {
		t.Fatalf("logs POST status=%d allow=%q calls=%d", rec.Code, rec.Header().Get("Allow"), fake.calls())
	}
	if env := decodeError(t, rec); env.Code != "task.method" {
		t.Fatalf("logs POST code = %q", env.Code)
	}
}

func TestProviderQueryRouteReturnsLocalSnapshotFacts(t *testing.T) {
	fake := &fakeTasks{provider: api.ProviderQuery{
		TaskID: "task-1", Source: api.ProviderQuerySourceLocal, Status: "running", Stage: "provider_accepted",
		Attempts: 1, ProviderRequestID: "prov-1", ProviderCancelStatus: "requested",
		CancelRequested: true, CancelReason: "owner changed mind",
	}}
	handler := newTestHandler(t, fake, "user-1")
	rec := serve(handler, http.MethodGet, "/api/tasks/task-1/provider-query", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.providerCalls != 1 || fake.providerID != "task-1" ||
		fake.lastCaller.UserID != "user-1" || fake.lastCaller.OwnerKind != "user" {
		t.Fatalf("provider query call = calls %d id %q principal %+v", fake.providerCalls, fake.providerID, fake.lastCaller)
	}
	var got api.ProviderQuery
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("response JSON: %v body=%s", err, rec.Body.String())
	}
	if got.TaskID != "task-1" || got.Source != api.ProviderQuerySourceLocal || got.Status != "running" ||
		got.Stage != "provider_accepted" || got.Attempts != 1 || got.ProviderRequestID != "prov-1" ||
		got.ProviderCancelStatus != "requested" || !got.CancelRequested || got.CancelReason != "owner changed mind" {
		t.Fatalf("provider query = %+v", got)
	}
}

func TestProviderQueryRouteDoesNotLeakExistenceAndClassifiesErrors(t *testing.T) {
	var bodies []string
	for _, err := range []error{api.ErrNotFound, api.ErrDenied} {
		fake := &fakeTasks{providerErr: err}
		rec := serve(newTestHandler(t, fake, "user-2"), http.MethodGet, "/api/tasks/task-1/provider-query", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%v status = %d, want 404", err, rec.Code)
		}
		bodies = append(bodies, rec.Body.String())
		if env := decodeError(t, rec); env.Code != "task.not_found" {
			t.Fatalf("provider query not-found envelope = %+v", env)
		}
	}
	if len(bodies) != 2 || bodies[0] != bodies[1] {
		t.Fatalf("missing/denied provider bodies differ: %q", bodies)
	}
	fake := &fakeTasks{providerErr: api.ErrInvalid}
	rec := serve(newTestHandler(t, fake, "user-1"), http.MethodGet, "/api/tasks/task-1/provider-query", "")
	if rec.Code != http.StatusBadRequest || decodeError(t, rec).Code != "task.invalid" {
		t.Fatalf("provider invalid status=%d body=%s", rec.Code, rec.Body.String())
	}
	fake = &fakeTasks{}
	rec = serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1/provider-query", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" || fake.calls() != 0 {
		t.Fatalf("provider POST status=%d allow=%q calls=%d", rec.Code, rec.Header().Get("Allow"), fake.calls())
	}
	if env := decodeError(t, rec); env.Code != "task.method" {
		t.Fatalf("provider POST code = %q", env.Code)
	}
}

func TestRequeueRouteForwardsRequestValidatesKeyAndClassifiesErrors(t *testing.T) {
	fake := &fakeTasks{requeueResult: api.RequeueResult{
		TaskID: "task-1", Status: "queued", AttemptNo: 2, LeaseEpoch: 3, Replayed: false,
	}}
	handler := newTestHandler(t, fake, "user-1")
	rec := serve(handler, http.MethodPost, "/api/tasks/task-1/requeue", `{"idempotency_key":"k-1","reason":"retry timeout"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.requeueCalls != 1 || fake.lastCaller.UserID != "user-1" || fake.lastCaller.OwnerKind != "user" {
		t.Fatalf("requeue call = %d principal=%+v", fake.requeueCalls, fake.lastCaller)
	}
	wantReq := api.RequeueRequest{TaskID: "task-1", IdempotencyKey: "k-1", ActorUserID: "user-1", Reason: "retry timeout"}
	if fake.requeueReq != wantReq {
		t.Fatalf("requeue req = %+v, want %+v", fake.requeueReq, wantReq)
	}
	var got api.RequeueResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("response JSON: %v body=%s", err, rec.Body.String())
	}
	if got != fake.requeueResult {
		t.Fatalf("requeue response = %+v, want %+v", got, fake.requeueResult)
	}

	// Missing key, blank key, empty body and unknown fields fail before service.
	for name, tc := range map[string]struct {
		body string
		code string
	}{
		"empty":         {"", "task.invalid"},
		"missing_key":   {`{"reason":"x"}`, "task.invalid"},
		"blank_key":     {`{"idempotency_key":"   "}`, "task.invalid"},
		"unknown_actor": {`{"idempotency_key":"k","actor_user_id":"user-2"}`, "task.body"},
	} {
		fake := &fakeTasks{}
		rec := serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1/requeue", tc.body)
		if rec.Code != http.StatusBadRequest || decodeError(t, rec).Code != tc.code || fake.calls() != 0 {
			t.Fatalf("%s status=%d body=%s calls=%d", name, rec.Code, rec.Body.String(), fake.calls())
		}
	}

	cases := []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrRetryCapUnavailable, http.StatusConflict, "task.retry_cap_unavailable"},
		{api.ErrConflict, http.StatusConflict, "task.conflict"},
		{api.ErrMediaRecoveryRefunded, http.StatusConflict, "task.media_recovery_refunded"},
		{api.ErrChargeLimitExceeded, http.StatusConflict, "task.charge_limit_exceeded"},
		{api.ErrDenied, http.StatusForbidden, "task.forbidden"},
		{api.ErrNotFound, http.StatusNotFound, "task.not_found"},
		{api.ErrInvalid, http.StatusBadRequest, "task.invalid"},
		{api.ErrBillingUnavailable, http.StatusServiceUnavailable, "task.billing_unavailable"},
		{errors.New("boom"), http.StatusInternalServerError, "task.internal"},
	}
	for _, tc := range cases {
		fake := &fakeTasks{requeueErr: tc.err}
		rec := serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1/requeue", `{"idempotency_key":"k-1"}`)
		if rec.Code != tc.status || decodeError(t, rec).Code != tc.code {
			t.Fatalf("err %v status=%d body=%s", tc.err, rec.Code, rec.Body.String())
		}
	}

	fake = &fakeTasks{}
	rec = serve(newTestHandler(t, fake, "user-1"), http.MethodGet, "/api/tasks/task-1/requeue", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" || fake.calls() != 0 {
		t.Fatalf("requeue GET status=%d allow=%q calls=%d", rec.Code, rec.Header().Get("Allow"), fake.calls())
	}
}

func TestAttemptsRouteReturnsOwnerHistoryAndHidesForeignExistence(t *testing.T) {
	fake := &fakeTasks{attempts: []api.AttemptRecord{{
		AttemptID: "att-1", TaskID: "task-1", AttemptNo: 2, LeaseEpoch: 3, Status: "queued",
	}}}
	handler := newTestHandler(t, fake, "user-1")
	rec := serve(handler, http.MethodGet, "/api/tasks/task-1/attempts", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.attemptsCalls != 1 || fake.attemptsID != "task-1" || fake.lastCaller.UserID != "user-1" {
		t.Fatalf("attempts call=%d id=%q principal=%+v", fake.attemptsCalls, fake.attemptsID, fake.lastCaller)
	}
	var got []api.AttemptRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("response JSON: %v body=%s", err, rec.Body.String())
	}
	if len(got) != 1 || got[0].AttemptID != "att-1" || got[0].AttemptNo != 2 || got[0].LeaseEpoch != 3 || got[0].Status != "queued" {
		t.Fatalf("attempts = %+v", got)
	}

	// Nil attempts marshal as [] rather than null.
	fake.attempts = nil
	rec = serve(handler, http.MethodGet, "/api/tasks/task-1/attempts", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty attempts status=%d body=%s", rec.Code, rec.Body.String())
	}

	var bodies []string
	for _, err := range []error{api.ErrNotFound, api.ErrDenied} {
		fake := &fakeTasks{attemptsErr: err}
		rec := serve(newTestHandler(t, fake, "user-2"), http.MethodGet, "/api/tasks/task-1/attempts", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%v status = %d, want 404", err, rec.Code)
		}
		bodies = append(bodies, rec.Body.String())
	}
	if len(bodies) != 2 || bodies[0] != bodies[1] {
		t.Fatalf("missing/denied attempt bodies differ: %q", bodies)
	}

	fake = &fakeTasks{}
	rec = serve(newTestHandler(t, fake, "user-1"), http.MethodPost, "/api/tasks/task-1/attempts", "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" || fake.calls() != 0 {
		t.Fatalf("attempts POST status=%d allow=%q calls=%d", rec.Code, rec.Header().Get("Allow"), fake.calls())
	}
}
