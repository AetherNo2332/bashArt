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
)

type fakeCallLogRecovery struct {
	recover      func(context.Context, string, string, api.CallLogMediaRecoveryRequest) (api.CallLogMediaRecoveryResult, error)
	recoverBatch func(context.Context, string, api.CallLogMediaRecoveryBatchRequest) (api.CallLogMediaRecoveryBatchResult, error)
	query        func(context.Context, string, string, api.UpstreamTaskQueryRequest) (api.UpstreamTaskQueryResult, error)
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

func (f *fakeCallLogRecovery) QueryUpstreamTask(ctx context.Context, actor, logID string, req api.UpstreamTaskQueryRequest) (api.UpstreamTaskQueryResult, error) {
	if f.query != nil {
		return f.query(ctx, actor, logID, req)
	}
	return api.UpstreamTaskQueryResult{}, api.ErrNotFound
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
	rec := &fakeCallLogRecovery{query: func(_ context.Context, _, logID string, req api.UpstreamTaskQueryRequest) (api.UpstreamTaskQueryResult, error) {
		if logID != "l1" {
			t.Errorf("logID = %q", logID)
		}
		return api.UpstreamTaskQueryResult{TaskID: "t1", Status: "succeeded"}, nil
	}}
	h, err := newRecoveryTestHandler(rec, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/l1/query-task", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var result api.UpstreamTaskQueryResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.TaskID != "t1" {
		t.Fatalf("result = %+v", result)
	}
}

func TestQueryTaskRoutePassesBody(t *testing.T) {
	rec := &fakeCallLogRecovery{query: func(_ context.Context, _, _ string, req api.UpstreamTaskQueryRequest) (api.UpstreamTaskQueryResult, error) {
		if req.ProviderRequestID != "pr-1" {
			t.Errorf("provider request id = %q", req.ProviderRequestID)
		}
		return api.UpstreamTaskQueryResult{}, nil
	}}
	h, err := newRecoveryTestHandler(rec, true)
	if err != nil {
		t.Fatal(err)
	}
	response := postRecoveryJSON(t, h, "/admin/api-logs/l1/query-task", map[string]any{"provider_request_id": "pr-1"})
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestRecoveryNilSeamFailsClosed(t *testing.T) {
	h, err := newRecoveryTestHandler(nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/api-logs/l1/recover-media", "/admin/api-logs/recover-batch", "/admin/api-logs/l1/query-task"} {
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
