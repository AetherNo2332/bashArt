package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/feedback/api"
)

type fakeService struct {
	submitFn  func(ctx context.Context, actor string, req api.SubmitRequest) (api.Feedback, error)
	listFn    func(ctx context.Context, userID string, q api.ListMineQuery) (api.FeedbackPage, error)
	adminList func(ctx context.Context, q api.AdminListQuery) (api.FeedbackPage, error)
	adminGet  func(ctx context.Context, id string) (api.Feedback, error)
	updateFn  func(ctx context.Context, actor, id string, req api.AdminUpdateRequest) (api.Feedback, error)
	archiveFn func(ctx context.Context, actor, id string, expectedRevision int64) (api.Feedback, error)
	deleteFn  func(ctx context.Context, actor, id string) error
}

func (f *fakeService) Submit(ctx context.Context, actor string, req api.SubmitRequest) (api.Feedback, error) {
	if f.submitFn == nil {
		return api.Feedback{}, errors.New("unexpected Submit")
	}
	return f.submitFn(ctx, actor, req)
}

func (f *fakeService) ListMine(ctx context.Context, userID string, q api.ListMineQuery) (api.FeedbackPage, error) {
	if f.listFn == nil {
		return api.FeedbackPage{}, errors.New("unexpected ListMine")
	}
	return f.listFn(ctx, userID, q)
}

func (f *fakeService) AdminList(ctx context.Context, q api.AdminListQuery) (api.FeedbackPage, error) {
	if f.adminList == nil {
		return api.FeedbackPage{}, errors.New("unexpected AdminList")
	}
	return f.adminList(ctx, q)
}

func (f *fakeService) AdminGet(ctx context.Context, id string) (api.Feedback, error) {
	if f.adminGet == nil {
		return api.Feedback{}, errors.New("unexpected AdminGet")
	}
	return f.adminGet(ctx, id)
}

func (f *fakeService) AdminUpdate(ctx context.Context, actor, id string, req api.AdminUpdateRequest) (api.Feedback, error) {
	if f.updateFn == nil {
		return api.Feedback{}, errors.New("unexpected AdminUpdate")
	}
	return f.updateFn(ctx, actor, id, req)
}

func (f *fakeService) AdminArchive(ctx context.Context, actor, id string, expectedRevision int64) (api.Feedback, error) {
	if f.archiveFn == nil {
		return api.Feedback{}, errors.New("unexpected AdminArchive")
	}
	return f.archiveFn(ctx, actor, id, expectedRevision)
}

func (f *fakeService) AdminDelete(ctx context.Context, actor, id string) error {
	if f.deleteFn == nil {
		return errors.New("unexpected AdminDelete")
	}
	return f.deleteFn(ctx, actor, id)
}

func newTestHandler(t *testing.T, svc *fakeService, userFn func(*http.Request) (string, bool), adminFn func(*http.Request) (string, error)) *Handler {
	t.Helper()
	h, err := New(Deps{
		UserFeedback:  svc,
		AdminFeedback: svc,
		UserID:        userFn,
		AdminActor:    adminFn,
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return h
}

func serve(h *Handler, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestNew_ValidatesPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("expected error for missing deps")
	}
	svc := &fakeService{}
	if _, err := New(Deps{UserFeedback: svc, AdminFeedback: svc}); err == nil {
		t.Fatal("expected error for missing auth resolvers")
	}
}

func TestAuthFailsClosed(t *testing.T) {
	svc := &fakeService{}
	unauth := newTestHandler(t, svc,
		func(*http.Request) (string, bool) { return "", false },
		func(*http.Request) (string, error) { return "", api.ErrUnauthenticated },
	)

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/feedbacks"},
		{http.MethodGet, "/feedbacks/mine"},
		{http.MethodGet, "/admin/feedbacks"},
		{http.MethodGet, "/admin/feedbacks/fb-1"},
		{http.MethodPatch, "/admin/feedbacks/fb-1"},
		{http.MethodPost, "/admin/feedbacks/fb-1/archive"},
		{http.MethodDelete, "/admin/feedbacks/fb-1"},
	} {
		rec := serve(unauth, tc.method, tc.path, `{}`)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s unauth status = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}

	forbidden := newTestHandler(t, svc,
		func(*http.Request) (string, bool) { return "user-1", true },
		func(*http.Request) (string, error) { return "", errors.New("not admin") },
	)
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/admin/feedbacks"},
		{http.MethodGet, "/admin/feedbacks/fb-1"},
		{http.MethodPatch, "/admin/feedbacks/fb-1"},
		{http.MethodPost, "/admin/feedbacks/fb-1/archive"},
		{http.MethodDelete, "/admin/feedbacks/fb-1"},
	} {
		rec := serve(forbidden, tc.method, tc.path, `{}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s forbidden status = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}
}

func TestUserSubmitAndListMine(t *testing.T) {
	svc := &fakeService{
		submitFn: func(_ context.Context, actor string, req api.SubmitRequest) (api.Feedback, error) {
			if actor != "user-1" || req.Category != api.CategoryBug || req.Title != "Bug" {
				t.Fatalf("unexpected submit args: actor=%q req=%+v", actor, req)
			}
			return api.Feedback{ID: "fb-1", UserID: actor, Category: req.Category, Title: req.Title, Status: api.StatusOpen, Revision: 1}, nil
		},
		listFn: func(_ context.Context, userID string, q api.ListMineQuery) (api.FeedbackPage, error) {
			if userID != "user-1" || q.Page != 2 || q.PageSize != 15 || q.Status != "open" {
				t.Fatalf("unexpected list mine args: userID=%q q=%+v", userID, q)
			}
			return api.FeedbackPage{Items: []api.Feedback{{ID: "fb-1"}}, Total: 1, Page: 2, PageSize: 15}, nil
		},
	}
	h := newTestHandler(t, svc,
		func(*http.Request) (string, bool) { return "user-1", true },
		func(*http.Request) (string, error) { return "admin-1", nil },
	)

	rec := serve(h, http.MethodPost, "/feedbacks", `{"category":"bug","title":"Bug","content":"Details"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("submit status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = serve(h, http.MethodGet, "/feedbacks/mine?page=2&page_size=15&status=open", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list mine status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = serve(h, http.MethodGet, "/feedbacks/mine?page=abc", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed page status = %d, want 400", rec.Code)
	}
}

func TestAdminListGetUpdateCASArchiveDelete(t *testing.T) {
	archivedAt := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	svc := &fakeService{
		adminList: func(_ context.Context, q api.AdminListQuery) (api.FeedbackPage, error) {
			if q.Status != "open" || q.Category != "billing" || q.UserID != "u1" || q.Keyword != "receipt" {
				t.Fatalf("unexpected admin list query: %+v", q)
			}
			return api.FeedbackPage{Items: []api.Feedback{{ID: "fb-1"}}, Total: 1, Page: 1, PageSize: 20}, nil
		},
		adminGet: func(_ context.Context, id string) (api.Feedback, error) {
			if id == "missing" {
				return api.Feedback{}, api.ErrNotFound
			}
			return api.Feedback{ID: id, Revision: 1}, nil
		},
		updateFn: func(_ context.Context, actor, id string, req api.AdminUpdateRequest) (api.Feedback, error) {
			if actor != "admin-1" || id != "fb-1" {
				t.Fatalf("actor=%q id=%q", actor, id)
			}
			if req.ExpectedRevision == 1 {
				return api.Feedback{}, api.ErrConflict
			}
			return api.Feedback{ID: id, Status: api.StatusInProgress, Revision: req.ExpectedRevision + 1}, nil
		},
		archiveFn: func(_ context.Context, actor, id string, expectedRevision int64) (api.Feedback, error) {
			if actor != "admin-1" || id != "fb-1" {
				t.Fatalf("actor=%q id=%q", actor, id)
			}
			if expectedRevision == 1 {
				return api.Feedback{}, api.ErrConflict
			}
			return api.Feedback{ID: id, Status: api.StatusArchived, Revision: expectedRevision + 1, ArchivedAt: &archivedAt}, nil
		},
		deleteFn: func(_ context.Context, actor, id string) error {
			if actor != "admin-1" {
				t.Fatalf("actor=%q", actor)
			}
			if id == "missing" {
				return api.ErrNotFound
			}
			return nil
		},
	}
	h := newTestHandler(t, svc,
		func(*http.Request) (string, bool) { return "user-1", true },
		func(*http.Request) (string, error) { return "admin-1", nil },
	)

	// Admin list with filters.
	rec := serve(h, http.MethodGet, "/admin/feedbacks?status=open&category=billing&user_id=u1&keyword=receipt", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin list status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Admin get ok + 404.
	if rec = serve(h, http.MethodGet, "/admin/feedbacks/fb-1", ""); rec.Code != http.StatusOK {
		t.Fatalf("admin get status = %d", rec.Code)
	}
	if rec = serve(h, http.MethodGet, "/admin/feedbacks/missing", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("admin get missing status = %d, want 404", rec.Code)
	}

	// Missing / non-positive expected_revision rejected with 400.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPatch, "/admin/feedbacks/fb-1", `{"status":"in_progress"}`},
		{http.MethodPatch, "/admin/feedbacks/fb-1", `{"status":"in_progress","expected_revision":0}`},
		{http.MethodPost, "/admin/feedbacks/fb-1/archive", `{}`},
		{http.MethodPost, "/admin/feedbacks/fb-1/archive", `{"expected_revision":-1}`},
	} {
		rec = serve(h, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"feedback.revision"`) {
			t.Fatalf("%s %s body=%s: code=%d resp=%s", tc.method, tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}

	// CAS conflict -> 409.
	rec = serve(h, http.MethodPatch, "/admin/feedbacks/fb-1", `{"status":"in_progress","expected_revision":1}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"feedback.conflict"`) {
		t.Fatalf("patch conflict = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = serve(h, http.MethodPost, "/admin/feedbacks/fb-1/archive", `{"expected_revision":1}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("archive conflict = %d body=%s", rec.Code, rec.Body.String())
	}

	// Valid update & archive -> 200.
	rec = serve(h, http.MethodPatch, "/admin/feedbacks/fb-1", `{"status":"in_progress","expected_revision":2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch ok = %d body=%s", rec.Code, rec.Body.String())
	}
	var updated api.Feedback
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil || updated.Revision != 3 {
		t.Fatalf("updated = %+v err=%v", updated, err)
	}
	rec = serve(h, http.MethodPost, "/admin/feedbacks/fb-1/archive", `{"expected_revision":3}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("archive ok = %d body=%s", rec.Code, rec.Body.String())
	}

	// Delete ok + 404.
	if rec = serve(h, http.MethodDelete, "/admin/feedbacks/fb-1", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete ok = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec = serve(h, http.MethodDelete, "/admin/feedbacks/missing", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing = %d, want 404", rec.Code)
	}

	// Method not allowed + unknown route.
	if rec = serve(h, http.MethodPost, "/admin/feedbacks", `{}`); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method not allowed = %d, want 405", rec.Code)
	}
	if rec = serve(h, http.MethodGet, "/feedbacks/unknown", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route = %d, want 404", rec.Code)
	}
}
