package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"bashart/backend/capability/channeladmin/api"
	taskapi "bashart/backend/capability/task/api"
)

type fakeCallLogRecovery struct {
	recover      func(context.Context, string, string, api.CallLogMediaRecoveryRequest) (api.CallLogMediaRecoveryResult, error)
	recoverBatch func(context.Context, string, api.CallLogMediaRecoveryBatchRequest) (api.CallLogMediaRecoveryBatchResult, error)
	recoverURL   func(context.Context, string, string, api.CallLogRecoverByURLRequest) (api.CallLogMediaRecoveryResult, error)
	adminQuery   func(context.Context, string, string, api.CallLogQueryUpstreamRequest) (api.CallLogQueryUpstreamResult, error)
	queryBatch   func(context.Context, string, api.CallLogQueryTaskBatchRequest) (api.CallLogQueryTaskBatchResult, error)
}

func (f *fakeCallLogRecovery) RecoverMedia(ctx context.Context, actor, logID string, req api.CallLogMediaRecoveryRequest) (api.CallLogMediaRecoveryResult, error) {
	if f.recover != nil {
		return f.recover(ctx, actor, logID, req)
	}
	return api.CallLogMediaRecoveryResult{}, api.ErrNotFound
}

func (f *fakeCallLogRecovery) RecoverMediaBatch(ctx context.Context, actor string, req api.CallLogMediaRecoveryBatchRequest) (api.CallLogMediaRecoveryBatchResult, error) {
	if f.recoverBatch != nil {
		return f.recoverBatch(ctx, actor, req)
	}
	return api.CallLogMediaRecoveryBatchResult{}, api.ErrNotFound
}

func (f *fakeCallLogRecovery) RecoverMediaByURL(ctx context.Context, actor, logID string, req api.CallLogRecoverByURLRequest) (api.CallLogMediaRecoveryResult, error) {
	if f.recoverURL != nil {
		return f.recoverURL(ctx, actor, logID, req)
	}
	return api.CallLogMediaRecoveryResult{}, api.ErrNotFound
}

func (f *fakeCallLogRecovery) AdminQueryUpstreamTask(ctx context.Context, actor, logID string, req api.CallLogQueryUpstreamRequest) (api.CallLogQueryUpstreamResult, error) {
	if f.adminQuery != nil {
		return f.adminQuery(ctx, actor, logID, req)
	}
	return api.CallLogQueryUpstreamResult{}, api.ErrNotFound
}

func (f *fakeCallLogRecovery) QueryUpstreamTaskBatch(ctx context.Context, actor string, req api.CallLogQueryTaskBatchRequest) (api.CallLogQueryTaskBatchResult, error) {
	if f.queryBatch != nil {
		return f.queryBatch(ctx, actor, req)
	}
	return api.CallLogQueryTaskBatchResult{}, api.ErrNotFound
}

func newRecoveryTestHandler(rec api.CallLogRecoveryAdmin, authorize bool) (*CallLogHandler, error) {
	auth := func(context.Context, *http.Request) (string, error) {
		if authorize {
			return "admin-1", nil
		}
		return "", errors.New("not admin")
	}
	return NewCallLogHandler(CallLogDeps{Reader: &fakeCallLogReader{}, RecoveryAdmin: rec, Authorize: auth})
}

func postRecoveryJSON(t *testing.T, h *CallLogHandler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, reader))
	return rec
}

func TestRecoveryRejectsUnauthorized(t *testing.T) {
	h, err := newRecoveryTestHandler(&fakeCallLogRecovery{}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec := postRecoveryJSON(t, h, "/admin/api-logs/l1/recover-media", map[string]any{"decision": "waive", "reason": "x"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRecoverMediaRouteSuccess(t *testing.T) {
	rec := &fakeCallLogRecovery{recover: func(_ context.Context, actor, logID string, req api.CallLogMediaRecoveryRequest) (api.CallLogMediaRecoveryResult, error) {
		if actor != "admin-1" || logID != "l1" || req.Decision != "restore_charge" || req.AmountMicrocredits != 120 {
			t.Errorf("unexpected call: actor=%q logID=%q req=%+v", actor, logID, req)
		}
		return api.CallLogMediaRecoveryResult{LogID: logID, TaskID: "t1", OrderID: "o1", Status: "recovered"}, nil
	}}
	h, err := newRecoveryTestHandler(rec, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/l1/recover-media", map[string]any{
		"decision": "restore_charge", "amount_microcredits": 120, "reason": "refunded video",
	})
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var result api.CallLogMediaRecoveryResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.LogID != "l1" || result.TaskID != "t1" || result.OrderID != "o1" {
		t.Fatalf("result = %+v", result)
	}
}

func TestRecoverMediaClassifiesErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"invalid request", api.ErrInvalidCallLog, http.StatusBadRequest},
		{"not found", api.ErrNotFound, http.StatusNotFound},
		{"unavailable", api.ErrOutboundUnavailable, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &fakeCallLogRecovery{recover: func(context.Context, string, string, api.CallLogMediaRecoveryRequest) (api.CallLogMediaRecoveryResult, error) {
				return api.CallLogMediaRecoveryResult{}, tc.err
			}}
			h, err := newRecoveryTestHandler(rec, true)
			if err != nil {
				t.Fatal(err)
			}
			response := postRecoveryJSON(t, h, "/admin/api-logs/l1/recover-media", map[string]any{"decision": "waive", "reason": "x"})
			if response.Code != tc.want {
				t.Fatalf("status=%d body=%s, want %d", response.Code, response.Body.String(), tc.want)
			}
		})
	}
}

func TestRecoverMediaMalformedBody(t *testing.T) {
	h, err := newRecoveryTestHandler(&fakeCallLogRecovery{}, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/api-logs/l1/recover-media", bytes.NewReader([]byte("{not-json"))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRecoverBatchRoutePartialSuccess(t *testing.T) {
	rec := &fakeCallLogRecovery{recoverBatch: func(_ context.Context, _ string, req api.CallLogMediaRecoveryBatchRequest) (api.CallLogMediaRecoveryBatchResult, error) {
		if len(req.Items) != 1 {
			t.Fatalf("items = %+v", req.Items)
		}
		return api.CallLogMediaRecoveryBatchResult{Items: []api.CallLogMediaRecoveryReceipt{
			{LogID: "l1", TaskID: "t1", Result: &api.CallLogMediaRecoveryResult{TaskID: "t1", Status: "recovered"}},
			{LogID: "l2", Error: api.ReceiptErrorCallLogNotFound},
		}}, nil
	}}
	h, err := newRecoveryTestHandler(rec, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/recover-batch", map[string]any{
		"items": []map[string]any{{"log_id": "l1", "decision": "waive", "reason": "a"}},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var batch api.CallLogMediaRecoveryBatchResult
	if err := json.Unmarshal(response.Body.Bytes(), &batch); err != nil {
		t.Fatal(err)
	}
	if len(batch.Items) != 2 || batch.Items[1].Error != api.ReceiptErrorCallLogNotFound {
		t.Fatalf("batch = %+v", batch.Items)
	}
}

func TestQueryTaskRouteEmptyBody(t *testing.T) {
	rec := &fakeCallLogRecovery{adminQuery: func(_ context.Context, _, logID string, req api.CallLogQueryUpstreamRequest) (api.CallLogQueryUpstreamResult, error) {
		if logID != "l1" {
			t.Errorf("logID = %q", logID)
		}
		return api.CallLogQueryUpstreamResult{TaskID: "t1", Status: "succeeded", Recovered: true}, nil
	}}
	h, err := newRecoveryTestHandler(rec, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/l1/query-task", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var result api.CallLogQueryUpstreamResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.TaskID != "t1" || result.Status != "succeeded" || !result.Recovered {
		t.Fatalf("result = %+v", result)
	}
}

func TestQueryTaskRoutePassesBody(t *testing.T) {
	rec := &fakeCallLogRecovery{adminQuery: func(_ context.Context, _, _ string, req api.CallLogQueryUpstreamRequest) (api.CallLogQueryUpstreamResult, error) {
		if req.ProviderRequestID != "pr-1" || req.Decision != "restore_charge" || req.IdempotencyKey != "idem-1" {
			t.Errorf("req = %+v", req)
		}
		return api.CallLogQueryUpstreamResult{}, nil
	}}
	h, err := newRecoveryTestHandler(rec, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/l1/query-task", map[string]any{
		"provider_request_id": "pr-1", "decision": "restore_charge", "idempotency_key": "idem-1",
	})
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestQueryTaskRouteMalformedBody(t *testing.T) {
	h, err := newRecoveryTestHandler(&fakeCallLogRecovery{}, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/api-logs/l1/query-task", bytes.NewReader([]byte("{not-json"))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRecoveryNilSeamFailsClosed(t *testing.T) {
	h, err := newRecoveryTestHandler(nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/api-logs/l1/recover-media", "/admin/api-logs/recover-batch", "/admin/api-logs/l1/recover-url", "/admin/api-logs/l1/query-task", "/admin/api-logs/query-task-batch"} {
		response := postRecoveryJSON(t, h, path, map[string]any{"decision": "waive", "reason": "x"})
		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s status=%d body=%s", path, response.Code, response.Body.String())
		}
	}
}

func TestRecoveryUnknownPostRouteIs404(t *testing.T) {
	h, err := newRecoveryTestHandler(&fakeCallLogRecovery{}, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/l1/unknown-action", map[string]any{})
	if response.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestPostRootApiLogsIs405(t *testing.T) {
	h, err := newRecoveryTestHandler(&fakeCallLogRecovery{}, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs", map[string]any{})
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if allow := response.Header().Get("Allow"); allow != "GET" {
		t.Fatalf("Allow = %q", allow)
	}
}

func TestRecoverURLRouteSuccess(t *testing.T) {
	rec := &fakeCallLogRecovery{recoverURL: func(_ context.Context, actor, logID string, req api.CallLogRecoverByURLRequest) (api.CallLogMediaRecoveryResult, error) {
		if actor != "admin-1" || logID != "l1" {
			t.Errorf("unexpected actor=%q logID=%q", actor, logID)
		}
		if req.SourceURL != "https://cdn.example.com/v/clip.mp4" || req.ProviderRequestID != "pr-1" ||
			req.Decision != "waive" || req.AmountMicrocredits != 0 || req.Reason != "refunded video" ||
			req.IdempotencyKey != "idem-1" {
			t.Errorf("unexpected req=%+v", req)
		}
		return api.CallLogMediaRecoveryResult{LogID: logID, TaskID: "t1", OrderID: "o1", Status: "recovered"}, nil
	}}
	h, err := newRecoveryTestHandler(rec, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/l1/recover-url", map[string]any{
		"url": "https://cdn.example.com/v/clip.mp4", "provider_request_id": "pr-1",
		"decision": "waive", "reason": "refunded video", "idempotency_key": "idem-1",
	})
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var result api.CallLogMediaRecoveryResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.LogID != "l1" || result.TaskID != "t1" || result.OrderID != "o1" {
		t.Fatalf("result = %+v", result)
	}
}

func TestRecoverURLRoutePassesBodyAndRejectsUnauthorized(t *testing.T) {
	called := false
	rec := &fakeCallLogRecovery{recoverURL: func(_ context.Context, _, _ string, req api.CallLogRecoverByURLRequest) (api.CallLogMediaRecoveryResult, error) {
		called = true
		if req.ProviderRequestID != "pr-1" {
			t.Errorf("provider request id = %q", req.ProviderRequestID)
		}
		return api.CallLogMediaRecoveryResult{}, nil
	}}
	h, err := newRecoveryTestHandler(rec, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/l1/recover-url", map[string]any{
		"url": "https://cdn.example.com/v/clip.mp4", "provider_request_id": "pr-1",
		"decision": "waive", "reason": "x",
	})
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if !called {
		t.Fatal("recover-url seam was not called")
	}

	deny, err := newRecoveryTestHandler(rec, false)
	if err != nil {
		t.Fatal(err)
	}
	denied := postRecoveryJSON(t, deny, "/admin/api-logs/l1/recover-url", map[string]any{
		"url": "https://cdn.example.com/v/clip.mp4", "decision": "waive", "reason": "x",
	})
	if denied.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", denied.Code, denied.Body.String())
	}
}

func TestRecoverURLRouteClassifiesErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"invalid request", api.ErrInvalidCallLog, http.StatusBadRequest},
		{"not found", api.ErrNotFound, http.StatusNotFound},
		{"unavailable", api.ErrOutboundUnavailable, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &fakeCallLogRecovery{recoverURL: func(context.Context, string, string, api.CallLogRecoverByURLRequest) (api.CallLogMediaRecoveryResult, error) {
				return api.CallLogMediaRecoveryResult{}, tc.err
			}}
			h, err := newRecoveryTestHandler(rec, true)
			if err != nil {
				t.Fatal(err)
			}
			response := postRecoveryJSON(t, h, "/admin/api-logs/l1/recover-url", map[string]any{
				"url": "https://cdn.example.com/v/clip.mp4", "decision": "waive", "reason": "x",
			})
			if response.Code != tc.want {
				t.Fatalf("status=%d body=%s, want %d", response.Code, response.Body.String(), tc.want)
			}
		})
	}
}

// TestRecoveryTaskErrorClassification pins the 3B mapping of task-owned
// recovery/query sentinels onto HTTP status codes across the recover-media,
// recover-url and query-task routes. Conflicts must surface 409 rather than a
// fallback 500; classification is by errors.Is, never by message string.
func TestRecoveryTaskErrorClassification(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"not found", taskapi.ErrNotFound, http.StatusNotFound},
		{"invalid", taskapi.ErrInvalid, http.StatusBadRequest},
		{"recovery invalid request", taskapi.ErrRecoveryInvalidRequest, http.StatusBadRequest},
		{"state conflict", taskapi.ErrRecoveryStateConflict, http.StatusConflict},
		{"idempotency conflict", taskapi.ErrRecoveryIdempotencyConflict, http.StatusConflict},
		{"refunded", taskapi.ErrMediaRecoveryRefunded, http.StatusConflict},
		{"unavailable", taskapi.ErrRecoveryUnavailable, http.StatusServiceUnavailable},
	}
	routes := []struct {
		name string
		path string
		body any
		hook func(*fakeCallLogRecovery, error)
	}{
		{"recover-media", "/admin/api-logs/l1/recover-media", map[string]any{"decision": "waive", "reason": "x"},
			func(f *fakeCallLogRecovery, err error) {
				f.recover = func(context.Context, string, string, api.CallLogMediaRecoveryRequest) (api.CallLogMediaRecoveryResult, error) {
					return api.CallLogMediaRecoveryResult{}, err
				}
			}},
		{"recover-url", "/admin/api-logs/l1/recover-url", map[string]any{
			"url": "https://cdn.example.com/v/clip.mp4", "decision": "waive", "reason": "x",
		},
			func(f *fakeCallLogRecovery, err error) {
				f.recoverURL = func(context.Context, string, string, api.CallLogRecoverByURLRequest) (api.CallLogMediaRecoveryResult, error) {
					return api.CallLogMediaRecoveryResult{}, err
				}
			}},
		{"query-task", "/admin/api-logs/l1/query-task", nil,
			func(f *fakeCallLogRecovery, err error) {
				f.adminQuery = func(context.Context, string, string, api.CallLogQueryUpstreamRequest) (api.CallLogQueryUpstreamResult, error) {
					return api.CallLogQueryUpstreamResult{}, err
				}
			}},
	}
	for _, route := range routes {
		t.Run(route.name, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					fake := &fakeCallLogRecovery{}
					route.hook(fake, tc.err)
					h, err := newRecoveryTestHandler(fake, true)
					if err != nil {
						t.Fatal(err)
					}
					response := postRecoveryJSON(t, h, route.path, route.body)
					if response.Code != tc.want {
						t.Fatalf("status=%d body=%s, want %d", response.Code, response.Body.String(), tc.want)
					}
					var envelope map[string]string
					if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
						t.Fatal(err)
					}
					if envelope["code"] != "channeladmin.error" {
						t.Fatalf("envelope code = %q", envelope["code"])
					}
					if envelope["message"] == "" {
						t.Fatal("envelope message is empty")
					}
				})
			}
		})
	}
}

func TestRecoverURLMalformedBody(t *testing.T) {
	h, err := newRecoveryTestHandler(&fakeCallLogRecovery{}, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/api-logs/l1/recover-url", bytes.NewReader([]byte("{not-json"))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRecoverURLGetIsNotFound(t *testing.T) {
	h, err := newRecoveryTestHandler(&fakeCallLogRecovery{}, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/l1/recover-url", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestQueryTaskBatchRoutePartialSuccess(t *testing.T) {
	rec := &fakeCallLogRecovery{queryBatch: func(_ context.Context, _ string, req api.CallLogQueryTaskBatchRequest) (api.CallLogQueryTaskBatchResult, error) {
		if len(req.Items) != 2 {
			t.Fatalf("items = %+v", req.Items)
		}
		return api.CallLogQueryTaskBatchResult{Items: []api.CallLogQueryTaskBatchReceipt{
			{LogID: "l1", TaskID: "t1", Result: &api.CallLogQueryUpstreamResult{TaskID: "t1", Status: "succeeded", Recovered: true}},
			{LogID: "l2", Error: api.ReceiptErrorTaskRecoveryFailed},
		}}, nil
	}}
	h, err := newRecoveryTestHandler(rec, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/query-task-batch", map[string]any{
		"items": []map[string]any{{"log_id": "l1"}, {"log_id": "l2"}},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var batch api.CallLogQueryTaskBatchResult
	if err := json.Unmarshal(response.Body.Bytes(), &batch); err != nil {
		t.Fatal(err)
	}
	if len(batch.Items) != 2 || batch.Items[1].Error != api.ReceiptErrorTaskRecoveryFailed {
		t.Fatalf("batch = %+v", batch.Items)
	}
}

func TestQueryTaskBatchRouteMalformedBody(t *testing.T) {
	h, err := newRecoveryTestHandler(&fakeCallLogRecovery{}, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/api-logs/query-task-batch", bytes.NewReader([]byte("{not-json"))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestQueryTaskBatchRouteUnauthorized(t *testing.T) {
	h, err := newRecoveryTestHandler(&fakeCallLogRecovery{}, false)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/query-task-batch", map[string]any{
		"items": []map[string]any{{"log_id": "l1"}},
	})
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestQueryTaskBatchRouteGetIsNotFound(t *testing.T) {
	h, err := newRecoveryTestHandler(&fakeCallLogRecovery{}, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/query-task-batch", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
