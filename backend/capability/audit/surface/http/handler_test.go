package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/audit/api"
	"bashart/backend/foundation/tx"
)

type fakeRecorder struct {
	appended   []api.Entry
	entries    []api.Entry
	total      int64
	appendErr  error
	queryErr   error
	lastFilter api.Filter
}

func (f *fakeRecorder) Append(_ context.Context, entry api.Entry) error {
	if f.appendErr != nil {
		return f.appendErr
	}
	f.appended = append(f.appended, entry)
	return nil
}

func (f *fakeRecorder) AppendTx(_ context.Context, _ tx.Tx, entry api.Entry) error {
	return f.Append(context.Background(), entry)
}

func (f *fakeRecorder) Query(_ context.Context, filter api.Filter) ([]api.Entry, int64, error) {
	f.lastFilter = filter
	if f.queryErr != nil {
		return nil, 0, f.queryErr
	}
	return f.entries, f.total, nil
}

// allowAdmin is the authorization port for tests: the session is already
// resolved before the handler sees it, so the port only hands back the actor.
func allowAdmin(context.Context, *http.Request) (string, error) { return "admin", nil }

func newHandler(t *testing.T, rec api.Recorder) *Handler {
	t.Helper()
	h, err := New(Deps{Recorder: rec, Authorize: allowAdmin})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return h
}

func TestNew_RequiresRecorder(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("nil recorder accepted")
	}
}

func TestNew_RequiresAuthorize(t *testing.T) {
	if _, err := New(Deps{Recorder: &fakeRecorder{}}); err == nil {
		t.Fatal("nil authorize port accepted")
	}
}

func TestServeHTTP_RequiresAdmin(t *testing.T) {
	cases := []struct {
		name      string
		authorize func(context.Context, *http.Request) (string, error)
	}{
		{"authorization rejected", func(context.Context, *http.Request) (string, error) {
			return "", errors.New("administrator authorization is required")
		}},
		{"empty actor", func(context.Context, *http.Request) (string, error) {
			return "  ", nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &fakeRecorder{}
			h, err := New(Deps{Recorder: rec, Authorize: tc.authorize})
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			for _, req := range []*http.Request{
				httptest.NewRequest(http.MethodGet, "/admin/audit", nil),
				httptest.NewRequest(http.MethodPost, "/admin/audit",
					strings.NewReader(`{"actor_user_id":"admin","action":"x","target_type":"user"}`)),
			} {
				resp := httptest.NewRecorder()
				h.ServeHTTP(resp, req)
				if resp.Code != http.StatusForbidden {
					t.Fatalf("%s: status = %d, want 403 (body=%s)", req.Method, resp.Code, resp.Body.String())
				}
				if !strings.Contains(resp.Body.String(), `"code":"audit.forbidden"`) {
					t.Fatalf("%s: body = %s", req.Method, resp.Body.String())
				}
			}
			if len(rec.appended) != 0 {
				t.Fatalf("unauthorized append reached recorder: %+v", rec.appended)
			}
		})
	}
}

func TestServeHTTP_ListsEntries(t *testing.T) {
	rec := &fakeRecorder{entries: []api.Entry{{ID: "id-1", Action: "x"}}, total: 1}
	h := newHandler(t, rec)
	req := httptest.NewRequest(http.MethodGet, "/admin/audit?actor_user_id=a1&limit=10", nil)
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), `"total":1`) || !strings.Contains(resp.Body.String(), `"id-1"`) {
		t.Fatalf("body = %s", resp.Body.String())
	}
	// The list response is the api.EntryPage envelope: decode it as the wire
	// shape rather than asserting on substring fragments.
	var page struct {
		Entries []api.Entry `json:"entries"`
		Total   int64       `json:"total"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode body: %v body=%s", err, resp.Body.String())
	}
	if page.Total != 1 || len(page.Entries) != 1 || page.Entries[0].ID != "id-1" {
		t.Fatalf("page = %+v, want one entry id-1 and total 1", page)
	}
	if ct := resp.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type = %q", ct)
	}
}

func TestServeHTTP_NilEntriesEmitNull(t *testing.T) {
	rec := &fakeRecorder{entries: nil, total: 0}
	h := newHandler(t, rec)
	req := httptest.NewRequest(http.MethodGet, "/admin/audit", nil)
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var page struct {
		Entries []api.Entry `json:"entries"`
		Total   int64       `json:"total"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode body: %v body=%s", err, resp.Body.String())
	}
	if page.Total != 0 || page.Entries != nil {
		t.Fatalf("page = %+v, want entries=null and total 0", page)
	}
	if !strings.Contains(resp.Body.String(), `"entries":null`) {
		t.Fatalf("body = %s, want entries: null", resp.Body.String())
	}
}

func TestServeHTTP_PassesMethodAndKeywordToQuery(t *testing.T) {
	rec := &fakeRecorder{entries: []api.Entry{{ID: "id-1"}}, total: 1}
	h := newHandler(t, rec)
	req := httptest.NewRequest(http.MethodGet, "/admin/audit?method=POST&keyword=alice", nil)
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if rec.lastFilter.Method != "POST" || rec.lastFilter.Keyword != "alice" {
		t.Fatalf("filter = %+v, want Method=POST Keyword=alice", rec.lastFilter)
	}
}

func TestServeHTTP_AppendsEntry(t *testing.T) {
	rec := &fakeRecorder{}
	h := newHandler(t, rec)
	body := `{"action":"user.suspend","target_type":"user","target_id":"u9","reason":"abuse report","request_id":"req-1","trace_id":"trace-1"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/audit", strings.NewReader(body))
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	if resp.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if len(rec.appended) != 1 || rec.appended[0].ActorUserID != "admin" {
		t.Fatalf("appended = %+v", rec.appended)
	}
	if rec.appended[0].Reason != "abuse report" || rec.appended[0].RequestID != "req-1" || rec.appended[0].TraceID != "trace-1" {
		t.Fatalf("accountability fields not projected: %+v", rec.appended[0])
	}
}

func TestServeHTTP_OverridesCallerSuppliedActor(t *testing.T) {
	rec := &fakeRecorder{}
	h, err := New(Deps{Recorder: rec, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/audit",
		strings.NewReader(`{"actor_user_id":"evil","action":"x","target_type":"user"}`))
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	if resp.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if len(rec.appended) != 1 || rec.appended[0].ActorUserID != "admin-1" {
		t.Fatalf("appended = %+v, want the authorized actor", rec.appended)
	}
}

func TestServeHTTP_IgnoresCallerSuppliedCreatedAt(t *testing.T) {
	rec := &fakeRecorder{}
	h := newHandler(t, rec)
	req := httptest.NewRequest(http.MethodPost, "/admin/audit",
		strings.NewReader(`{"action":"x","target_type":"user","created_at":"2001-02-03T04:05:06Z"}`))
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	if resp.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if len(rec.appended) != 1 {
		t.Fatalf("appended = %+v", rec.appended)
	}
	if !rec.appended[0].CreatedAt.IsZero() {
		t.Fatalf("created_at = %s, want zero so the journal stamps server time", rec.appended[0].CreatedAt)
	}
}

func TestServeHTTP_RejectsBadInput(t *testing.T) {
	h := newHandler(t, &fakeRecorder{})
	cases := []struct {
		name   string
		method string
		url    string
		body   string
		status int
	}{
		{"invalid json", http.MethodPost, "/admin/audit", "{", 400},
		{"trailing json", http.MethodPost, "/admin/audit", `{"actor_user_id":"a"} {}`, 400},
		{"unknown field", http.MethodPost, "/admin/audit", `{"surprise":true}`, 400},
		{"bad limit", http.MethodGet, "/admin/audit?limit=x", "", 400},
		{"bad offset", http.MethodGet, "/admin/audit?offset=x", "", 400},
		{"method", http.MethodDelete, "/admin/audit", "", 405},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
		resp := httptest.NewRecorder()
		h.ServeHTTP(resp, req)
		if resp.Code != tc.status {
			t.Errorf("%s: status = %d, want %d", tc.name, resp.Code, tc.status)
		}
	}
}

func TestServeHTTP_MapsClassifiedErrors(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		status  int
		code    string
		message string
		leak    string
	}{
		{
			name:    "invalid entry",
			err:     fmt.Errorf("%w: actor_user_id secret-detail", api.ErrInvalidEntry),
			status:  http.StatusBadRequest,
			code:    "audit.invalid_entry",
			message: "audit request rejected",
			leak:    "secret-detail",
		},
		{
			name:    "limit out of range",
			err:     fmt.Errorf("%w: limit must be <= 500", api.ErrLimitOutOfRange),
			status:  http.StatusBadRequest,
			code:    "audit.limit_out_of_range",
			message: "audit request rejected",
			leak:    "limit must be <= 500",
		},
		{
			name:    "store unavailable",
			err:     api.ErrStoreUnavailable,
			status:  http.StatusServiceUnavailable,
			code:    "audit.unavailable",
			message: "audit store unavailable",
		},
		{
			name:    "append-only ledger is a classified conflict",
			err:     api.ErrAppendOnlyLedger,
			status:  http.StatusConflict,
			code:    "audit.append_only",
			message: "audit request failed",
		},
		{
			name:    "unknown",
			err:     errors.New("mystery"),
			status:  http.StatusInternalServerError,
			code:    "audit.internal",
			message: "audit request failed",
			leak:    "mystery",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &fakeRecorder{appendErr: tc.err, queryErr: tc.err}
			handler := newHandler(t, rec)
			for _, req := range []*http.Request{
				httptest.NewRequest(http.MethodGet, "/admin/audit", nil),
				httptest.NewRequest(http.MethodPost, "/admin/audit",
					strings.NewReader(`{"actor_user_id":"a","action":"x","target_type":"user"}`)),
			} {
				resp := httptest.NewRecorder()
				handler.ServeHTTP(resp, req)
				if resp.Code != tc.status {
					t.Fatalf("%s: status = %d, want %d (body=%s)", req.Method, resp.Code, tc.status, resp.Body.String())
				}
				body := resp.Body.String()
				if !strings.Contains(body, `"code":"`+tc.code+`"`) {
					t.Fatalf("%s: body = %s, want code %q", req.Method, body, tc.code)
				}
				if !strings.Contains(body, `"message":"`+tc.message+`"`) {
					t.Fatalf("%s: body = %s, want fixed message %q", req.Method, body, tc.message)
				}
				if tc.leak != "" && strings.Contains(body, tc.leak) {
					t.Fatalf("%s: internal detail leaked: %s", req.Method, body)
				}
			}
		})
	}
}
