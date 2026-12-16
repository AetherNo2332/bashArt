package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/modules/drama/api"
)

type stubService struct {
	service
	create   func(ctx context.Context, caller api.Caller, req api.CreateWorkRequest) (api.Work, error)
	list     func(ctx context.Context, caller api.Caller) ([]api.Work, error)
	get      func(ctx context.Context, caller api.Caller, workID string) (api.WorkDetail, error)
	dispatch func(ctx context.Context, caller api.Caller, workID string) (api.DispatchResult, error)
}

func (s *stubService) CreateWork(ctx context.Context, caller api.Caller, req api.CreateWorkRequest) (api.Work, error) {
	if s.create != nil {
		return s.create(ctx, caller, req)
	}
	return api.Work{}, nil
}

func (s *stubService) ListWorks(ctx context.Context, caller api.Caller) ([]api.Work, error) {
	if s.list != nil {
		return s.list(ctx, caller)
	}
	return nil, nil
}

func (s *stubService) GetWork(ctx context.Context, caller api.Caller, workID string) (api.WorkDetail, error) {
	if s.get != nil {
		return s.get(ctx, caller, workID)
	}
	return api.WorkDetail{}, nil
}

func (s *stubService) Dispatch(ctx context.Context, caller api.Caller, workID string) (api.DispatchResult, error) {
	if s.dispatch != nil {
		return s.dispatch(ctx, caller, workID)
	}
	return api.DispatchResult{}, nil
}

func newHandler(t *testing.T, svc service, principal func(*http.Request) (api.Caller, error)) *Handler {
	t.Helper()
	h, err := New(Deps{Service: svc, Principal: principal})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHandlerRequiresTrustedCallerAndStrictBody(t *testing.T) {
	svc := &stubService{}
	h := newHandler(t, svc, func(*http.Request) (api.Caller, error) { return api.Caller{}, errors.New("no session") })
	req := httptest.NewRequest(http.MethodGet, "/api/drama/works", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing principal must be 401, got %d", rec.Code)
	}

	h = newHandler(t, svc, func(*http.Request) (api.Caller, error) { return api.Caller{UserID: "u1"}, nil })
	body := bytes.NewBufferString(`{"title":"剧","unknown_field":true}`)
	req = httptest.NewRequest(http.MethodPost, "/api/drama/works", body)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown JSON field must be 400, got %d", rec.Code)
	}
}

func TestHandlerCreateAndReadRoutesUsePrincipal(t *testing.T) {
	var gotCaller api.Caller
	svc := &stubService{
		create: func(_ context.Context, caller api.Caller, req api.CreateWorkRequest) (api.Work, error) {
			gotCaller = caller
			return api.Work{ID: "w1", Settings: api.WorkSettings{Title: req.Title}, Status: api.WorkDraft}, nil
		},
		get: func(_ context.Context, caller api.Caller, workID string) (api.WorkDetail, error) {
			if workID == "missing" {
				return api.WorkDetail{}, api.ErrNotFound
			}
			if workID == "forbidden" {
				return api.WorkDetail{}, api.ErrDenied
			}
			return api.WorkDetail{Work: api.Work{ID: workID}}, nil
		},
		dispatch: func(_ context.Context, _ api.Caller, workID string) (api.DispatchResult, error) {
			switch workID {
			case "poor":
				return api.DispatchResult{}, api.ErrInsufficientBalance
			case "down":
				return api.DispatchResult{}, api.ErrUnavailable
			}
			return api.DispatchResult{WorkID: workID}, nil
		},
	}
	h := newHandler(t, svc, func(*http.Request) (api.Caller, error) { return api.Caller{UserID: "u1"}, nil })

	req := httptest.NewRequest(http.MethodPost, "/api/drama/works", strings.NewReader(`{"title":"短剧"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || gotCaller.UserID != "u1" {
		t.Fatalf("create route failed: %d %+v", rec.Code, gotCaller)
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created["id"] != "w1" {
		t.Fatalf("unexpected create response: %s %v", rec.Body.String(), err)
	}

	for path, want := range map[string]int{
		"/api/drama/works/w1":        http.StatusOK,
		"/api/drama/works/missing":   http.StatusNotFound,
		"/api/drama/works/forbidden": http.StatusForbidden,
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("GET %s = %d, want %d", path, rec.Code, want)
		}
	}
	for path, want := range map[string]int{
		"/api/drama/works/poor/dispatch": http.StatusPaymentRequired,
		"/api/drama/works/down/dispatch": http.StatusServiceUnavailable,
		"/api/drama/works/w1/dispatch":   http.StatusOK,
	} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("POST %s = %d, want %d", path, rec.Code, want)
		}
	}
	if rec := httptest.NewRecorder(); func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/drama/nope", nil)
		h.ServeHTTP(rec, req)
		return rec
	}().Code != http.StatusNotFound {
		t.Fatal("unknown route must be 404")
	}
}
