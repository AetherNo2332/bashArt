package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"bashart/backend/capability/task/api"
)

type fakeRecovery struct {
	recoverCalls int
	batchCalls   int
	urlCalls     int
	queryCalls   int
	lastActor    string
	lastReq      api.MediaRecoveryRequest
	lastURLReq   api.MediaRecoverByURLRequest
	lastQueryReq api.MediaQueryUpstreamRequest
	lastBatch    api.MediaRecoveryBatchRequest
	result       api.MediaRecoveryResult
	urlResult    api.MediaRecoverURLResult
	queryResult  api.MediaQueryUpstreamResult
	batchResult  api.MediaRecoveryBatchResult
	recoverErr   error
	urlErr       error
	queryErr     error
	batchErr     error
}

func (f *fakeRecovery) AdminRecoverMedia(_ context.Context, actor string, req api.MediaRecoveryRequest) (api.MediaRecoveryResult, error) {
	f.recoverCalls++
	f.lastActor = actor
	f.lastReq = req
	return f.result, f.recoverErr
}

func (f *fakeRecovery) AdminRecoverMediaByURL(_ context.Context, actor string, req api.MediaRecoverByURLRequest) (api.MediaRecoverURLResult, error) {
	f.urlCalls++
	f.lastActor = actor
	f.lastURLReq = req
	return f.urlResult, f.urlErr
}

func (f *fakeRecovery) AdminQueryUpstreamTask(_ context.Context, actor string, req api.MediaQueryUpstreamRequest) (api.MediaQueryUpstreamResult, error) {
	f.queryCalls++
	f.lastActor = actor
	f.lastQueryReq = req
	return f.queryResult, f.queryErr
}

func (f *fakeRecovery) RecoverMediaBatch(_ context.Context, actor string, req api.MediaRecoveryBatchRequest) (api.MediaRecoveryBatchResult, error) {
	f.batchCalls++
	f.lastActor = actor
	f.lastBatch = req
	return f.batchResult, f.batchErr
}

func newRecoveryHandler(t *testing.T, recovery *fakeRecovery, caller, actor string, actorErr error) *Handler {
	t.Helper()
	tasks := &fakeTasks{}
	handler, err := New(Deps{
		Tasks: tasks,
		UserID: func(*http.Request) (string, bool) {
			if caller == "" {
				return "", false
			}
			return caller, true
		},
		AdminTasks: tasks,
		AdminActor: func(*http.Request) (string, error) { return actor, actorErr },
		Recovery:   recovery,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func TestAdminRecover_GatesBeforeService(t *testing.T) {
	endpoints := []struct {
		method string
		target string
		body   string
	}{
		{http.MethodPost, "/admin/tasks/task-1/recover", `{"decision":"waive","reason":"recover"}`},
		{http.MethodPost, "/admin/tasks/task-1/recover-url", `{"decision":"waive","source_url":"https://example.com/a.mp4","reason":"recover"}`},
		{http.MethodPost, "/admin/tasks/task-1/query-upstream", `{"reason":"recover"}`},
		{http.MethodPost, "/admin/tasks/recover-batch", `{"items":[]}`},
	}
	t.Run("anonymous is 401", func(t *testing.T) {
		for _, ep := range endpoints {
			spy := &fakeRecovery{}
			handler := newRecoveryHandler(t, spy, "", "admin-1", nil)
			rec := serve(handler, ep.method, ep.target, ep.body)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("%s %s status=%d want=401 body=%s", ep.method, ep.target, rec.Code, rec.Body.String())
			}
			if spy.recoverCalls+spy.batchCalls+spy.urlCalls+spy.queryCalls != 0 {
				t.Fatalf("%s reached recovery port", ep.target)
			}
		}
	})
	t.Run("non-administrator is 403", func(t *testing.T) {
		for _, ep := range endpoints {
			spy := &fakeRecovery{}
			handler := newRecoveryHandler(t, spy, "user-1", "", errors.New("not an administrator"))
			rec := serve(handler, ep.method, ep.target, ep.body)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s status=%d want=403 body=%s", ep.method, ep.target, rec.Code, rec.Body.String())
			}
			if spy.recoverCalls+spy.batchCalls+spy.urlCalls+spy.queryCalls != 0 {
				t.Fatalf("%s reached recovery port", ep.target)
			}
		}
	})
}

func TestAdminRecover_ForwardsActorAndBody(t *testing.T) {
	spy := &fakeRecovery{result: api.MediaRecoveryResult{TaskID: "task-1", OrderID: "order-1", Status: "recovered"}}
	handler := newRecoveryHandler(t, spy, "user-1", "admin-1", nil)
	rec := serve(handler, http.MethodPost, "/admin/tasks/task-1/recover",
		`{"decision":"restore_charge","amount_microcredits":500,"reason":"recover media","idempotency_key":"k-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if spy.recoverCalls != 1 || spy.lastActor != "admin-1" {
		t.Fatalf("calls=%d actor=%q", spy.recoverCalls, spy.lastActor)
	}
	if spy.lastReq.TaskID != "task-1" || spy.lastReq.Decision != "restore_charge" ||
		spy.lastReq.AmountMicrocredits != 500 || spy.lastReq.Reason != "recover media" ||
		spy.lastReq.IdempotencyKey != "k-1" {
		t.Fatalf("req=%+v", spy.lastReq)
	}
	var result api.MediaRecoveryResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	if result.TaskID != "task-1" || result.Status != "recovered" {
		t.Fatalf("result=%+v", result)
	}
}

func TestAdminRecoverURL_ForwardsActorAndBody(t *testing.T) {
	spy := &fakeRecovery{urlResult: api.MediaRecoverURLResult{
		TaskID: "task-1", OrderID: "order-1", Status: "recovered",
		Resource: api.TaskResource{ID: "asset-1"},
	}}
	handler := newRecoveryHandler(t, spy, "user-1", "admin-1", nil)
	rec := serve(handler, http.MethodPost, "/admin/tasks/task-1/recover-url",
		`{"decision":"restore_charge","amount_microcredits":500,"source_url":"https://user:pass@example.com/a.mp4?q=1#frag","reason":"recover media","idempotency_key":"k-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if spy.urlCalls != 1 || spy.lastActor != "admin-1" {
		t.Fatalf("calls=%d actor=%q", spy.urlCalls, spy.lastActor)
	}
	if spy.lastURLReq.TaskID != "task-1" || spy.lastURLReq.Decision != "restore_charge" ||
		spy.lastURLReq.AmountMicrocredits != 500 || spy.lastURLReq.Reason != "recover media" ||
		spy.lastURLReq.IdempotencyKey != "k-1" || spy.lastURLReq.SourceURL == "" {
		t.Fatalf("req=%+v", spy.lastURLReq)
	}
	var result api.MediaRecoverURLResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	if result.TaskID != "task-1" || result.Status != "recovered" || result.Resource.ID != "asset-1" {
		t.Fatalf("result=%+v", result)
	}
}

func TestAdminQueryUpstream_ForwardsActorAndBody(t *testing.T) {
	spy := &fakeRecovery{queryResult: api.MediaQueryUpstreamResult{
		TaskID: "task-1", OrderID: "order-1", UpstreamStatus: "succeeded", TaskStatus: "succeeded",
		Recovered: true, Resource: &api.TaskResource{ID: "asset-1"},
	}}
	handler := newRecoveryHandler(t, spy, "user-1", "admin-1", nil)
	rec := serve(handler, http.MethodPost, "/admin/tasks/task-1/query-upstream",
		`{"decision":"waive","reason":"recover media","idempotency_key":"k-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if spy.queryCalls != 1 || spy.lastActor != "admin-1" {
		t.Fatalf("calls=%d actor=%q", spy.queryCalls, spy.lastActor)
	}
	if spy.lastQueryReq.TaskID != "task-1" || spy.lastQueryReq.Decision != "waive" ||
		spy.lastQueryReq.Reason != "recover media" || spy.lastQueryReq.IdempotencyKey != "k-1" {
		t.Fatalf("req=%+v", spy.lastQueryReq)
	}
	var result api.MediaQueryUpstreamResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	if result.TaskID != "task-1" || !result.Recovered || result.Resource.ID != "asset-1" {
		t.Fatalf("result=%+v", result)
	}
}

func TestAdminRecoverBatch_ReturnsPartialSuccess(t *testing.T) {
	spy := &fakeRecovery{batchResult: api.MediaRecoveryBatchResult{Items: []api.MediaRecoveryReceipt{
		{TaskID: "task-1", Result: &api.MediaRecoveryResult{TaskID: "task-1", Status: "recovered"}},
		{TaskID: "task-2", Error: "task.recovery_state_conflict"},
	}}}
	handler := newRecoveryHandler(t, spy, "user-1", "admin-1", nil)
	rec := serve(handler, http.MethodPost, "/admin/tasks/recover-batch",
		`{"items":[{"task_id":"task-1","decision":"waive","reason":"recover"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if spy.batchCalls != 1 || spy.lastActor != "admin-1" {
		t.Fatalf("calls=%d actor=%q", spy.batchCalls, spy.lastActor)
	}
	var result api.MediaRecoveryBatchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	if len(result.Items) != 2 || result.Items[1].Error != "task.recovery_state_conflict" {
		t.Fatalf("batch=%+v", result.Items)
	}
}

func TestAdminRecover_MethodNotAllowed(t *testing.T) {
	spy := &fakeRecovery{}
	handler := newRecoveryHandler(t, spy, "user-1", "admin-1", nil)
	for _, target := range []string{"/admin/tasks/task-1/recover", "/admin/tasks/task-1/recover-url", "/admin/tasks/task-1/query-upstream", "/admin/tasks/recover-batch"} {
		rec := serve(handler, http.MethodGet, target, "")
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
			t.Fatalf("%s status=%d allow=%q", target, rec.Code, rec.Header().Get("Allow"))
		}
		if spy.recoverCalls+spy.batchCalls+spy.urlCalls+spy.queryCalls != 0 {
			t.Fatalf("%s reached recovery port", target)
		}
	}
}

func TestAdminRecover_NilPortIsUnavailable(t *testing.T) {
	tasks := &fakeTasks{}
	handler, err := New(Deps{
		Tasks:      tasks,
		UserID:     func(*http.Request) (string, bool) { return "user-1", true },
		AdminTasks: tasks,
		AdminActor: func(*http.Request) (string, error) { return "admin-1", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/admin/tasks/task-1/recover", "/admin/tasks/task-1/recover-url", "/admin/tasks/task-1/query-upstream", "/admin/tasks/recover-batch"} {
		rec := serve(handler, http.MethodPost, target, `{"decision":"waive","reason":"x"}`)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s status=%d body=%s", target, rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "task.recovery_unavailable" {
			t.Fatalf("%s code=%q", target, env.Code)
		}
	}
}

func TestAdminRecover_ErrorClassification(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrRecoveryInvalidRequest, http.StatusBadRequest, "task.invalid_request"},
		{api.ErrRecoveryStateConflict, http.StatusConflict, "task.recovery_state_conflict"},
		{api.ErrRecoveryIdempotencyConflict, http.StatusConflict, "task.recovery_idempotency_conflict"},
		{api.ErrRecoveryUnavailable, http.StatusServiceUnavailable, "task.recovery_unavailable"},
		{api.ErrNotFound, http.StatusNotFound, "task.not_found"},
	}
	for _, tc := range cases {
		spy := &fakeRecovery{recoverErr: tc.err}
		handler := newRecoveryHandler(t, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodPost, "/admin/tasks/task-1/recover", `{"decision":"waive","reason":"x"}`)
		if rec.Code != tc.status {
			t.Fatalf("err=%v status=%d want=%d", tc.err, rec.Code, tc.status)
		}
		if env := decodeError(t, rec); env.Code != tc.code {
			t.Fatalf("err=%v code=%q want=%q", tc.err, env.Code, tc.code)
		}
	}
}
