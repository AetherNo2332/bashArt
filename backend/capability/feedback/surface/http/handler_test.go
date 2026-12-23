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

// fakeFeedback lets each test install only the port it exercises; the remaining
// contract methods fail loudly so an unexpected call is visible.
type fakeFeedback struct {
	submitted    api.SubmitFeedbackInput
	submitter    string
	submitResult api.Feedback
	submitErr    error
	myQuery      api.MyFeedbackQuery
	myResult     api.FeedbackPage
	myErr        error
	adminQuery   api.AdminFeedbackQuery
	adminResult  api.FeedbackPage
	adminErr     error
	handledID    string
	handledActor string
	handledInput api.HandleFeedbackInput
	handleResult api.Feedback
	handleErr    error
	submitCalls  int
	myCalls      int
	adminCalls   int
	handleCalls  int
}

func (f *fakeFeedback) SubmitFeedback(_ context.Context, userID string, in api.SubmitFeedbackInput) (api.Feedback, error) {
	f.submitCalls++
	f.submitter = userID
	f.submitted = in
	return f.submitResult, f.submitErr
}

func (f *fakeFeedback) MyFeedbacks(_ context.Context, userID string, query api.MyFeedbackQuery) (api.FeedbackPage, error) {
	f.myCalls++
	if userID != "user-1" {
		return api.FeedbackPage{}, errors.New("unexpected caller " + userID)
	}
	f.myQuery = query
	return f.myResult, f.myErr
}

func (f *fakeFeedback) PageFeedbacks(_ context.Context, query api.AdminFeedbackQuery) (api.FeedbackPage, error) {
	f.adminCalls++
	f.adminQuery = query
	return f.adminResult, f.adminErr
}

func (f *fakeFeedback) HandleFeedback(_ context.Context, actor, id string, in api.HandleFeedbackInput) (api.Feedback, error) {
	f.handleCalls++
	f.handledActor = actor
	f.handledID = id
	f.handledInput = in
	return f.handleResult, f.handleErr
}

func newTestHandler(t *testing.T, fake *fakeFeedback) *Handler {
	t.Helper()
	return newTestHandlerWithAuth(t,
		func(*http.Request) (string, bool) { return "user-1", true },
		func(*http.Request) (string, error) { return "admin-1", nil },
		fake)
}

func newTestHandlerWithAuth(t *testing.T, userID func(*http.Request) (string, bool), admin func(*http.Request) (string, error), fake *fakeFeedback) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Submitter: fake, Reader: fake, Admin: fake,
		UserID: userID, AdminActor: admin,
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return handler
}

func serveFeedbackRequest(handler *Handler, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func decodeErrorCode(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	var envelope struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode error envelope %q: %v", recorder.Body.String(), err)
	}
	return envelope.Code
}

func TestSubmitFeedback_ForwardsTheResolvedCallerAndReturns201(t *testing.T) {
	at := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	fake := &fakeFeedback{submitResult: api.Feedback{
		ID: "fb-1", UserID: "user-1", Title: "导出失败", Content: "点了没反应",
		Kind: api.KindBug, Status: api.StatusPending, CreatedAt: at, UpdatedAt: at,
		AttachmentResourceIDs: []string{"res-1"},
	}}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodPost, "/api/feedback",
		`{"title":"导出失败","content":"点了没反应","kind":"bug","attachment_resource_ids":["res-1"]}`)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %s)", recorder.Code, recorder.Body.String())
	}
	if fake.submitter != "user-1" {
		t.Fatalf("submitter = %q, want the resolved session user", fake.submitter)
	}
	if fake.submitted.Title != "导出失败" || fake.submitted.Kind != api.KindBug ||
		len(fake.submitted.AttachmentResourceIDs) != 1 {
		t.Fatalf("forwarded input = %+v", fake.submitted)
	}
	var created api.Feedback
	if err := json.Unmarshal(recorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.ID != "fb-1" || created.Status != api.StatusPending {
		t.Fatalf("created = %+v", created)
	}
}

func TestSubmitFeedback_RejectsMalformedOrInvalidPayload(t *testing.T) {
	fake := &fakeFeedback{}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodPost, "/api/feedback", `{"title":`)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("malformed body status = %d, want 400", recorder.Code)
	}
	if code := decodeErrorCode(t, recorder); code != "feedback.body" {
		t.Fatalf("malformed body code = %q, want feedback.body", code)
	}

	fake.submitErr = api.ErrInvalidRequest
	recorder = serveFeedbackRequest(handler, http.MethodPost, "/api/feedback", `{"title":""}`)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid payload status = %d, want 400", recorder.Code)
	}
	if code := decodeErrorCode(t, recorder); code != "feedback.invalid" {
		t.Fatalf("invalid payload code = %q, want feedback.invalid", code)
	}
}

func TestMyFeedbacks_ReturnsTheOwnPage(t *testing.T) {
	fake := &fakeFeedback{myResult: api.FeedbackPage{
		Items: []api.Feedback{{ID: "fb-1", UserID: "user-1"}}, Total: 1, Page: 2, PageSize: 5,
	}}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodGet, "/api/feedback?page=2&page_size=5", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	if fake.myQuery.Page != 2 || fake.myQuery.PageSize != 5 {
		t.Fatalf("query = %+v, want page 2 size 5", fake.myQuery)
	}
	if fake.submitCalls != 0 {
		t.Fatalf("submitCalls = %d, want 0", fake.submitCalls)
	}
}

func TestUserFeedback_FailsClosedWithoutASession(t *testing.T) {
	fake := &fakeFeedback{}
	handler := newTestHandlerWithAuth(t,
		func(*http.Request) (string, bool) { return "", false },
		func(*http.Request) (string, error) { return "admin-1", nil },
		fake)

	recorder := serveFeedbackRequest(handler, http.MethodGet, "/api/feedback", "")
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", recorder.Code)
	}
	if fake.myCalls != 0 {
		t.Fatalf("myCalls = %d, want 0", fake.myCalls)
	}
}

func TestAdminFeedback_ForbidsANonAdministrator(t *testing.T) {
	fake := &fakeFeedback{}
	handler := newTestHandlerWithAuth(t,
		func(*http.Request) (string, bool) { return "user-1", true },
		func(*http.Request) (string, error) { return "", api.ErrForbidden },
		fake)

	for _, request := range []struct{ method, path, body string }{
		{http.MethodGet, "/admin/feedback", ""},
		{http.MethodPatch, "/admin/feedback/fb-1", `{"status":"resolved"}`},
	} {
		recorder := serveFeedbackRequest(handler, request.method, request.path, request.body)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf("%s %s status = %d, want 403", request.method, request.path, recorder.Code)
		}
		if code := decodeErrorCode(t, recorder); code != "feedback.forbidden" {
			t.Fatalf("%s %s code = %q, want feedback.forbidden", request.method, request.path, code)
		}
	}
	if fake.adminCalls != 0 || fake.handleCalls != 0 {
		t.Fatalf("adminCalls=%d handleCalls=%d, want 0 (authorization runs first)", fake.adminCalls, fake.handleCalls)
	}
}

func TestAdminFeedback_ListsEveryRowUnderTheFilter(t *testing.T) {
	fake := &fakeFeedback{adminResult: api.FeedbackPage{
		Items: []api.Feedback{{ID: "fb-1", UserID: "user-2"}}, Total: 1, Page: 1, PageSize: 20,
	}}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodGet, "/admin/feedback?status=resolved&kind=bug", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	if fake.adminQuery.Status != "resolved" || fake.adminQuery.Kind != "bug" || fake.adminQuery.Page != 1 {
		t.Fatalf("query = %+v, want status resolved kind bug page 1", fake.adminQuery)
	}
}

func TestAdminFeedbackByID_MapsNotFoundTo404(t *testing.T) {
	fake := &fakeFeedback{handleErr: api.ErrNotFound}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodPatch, "/admin/feedback/fb-absent", `{"status":"resolved"}`)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body %s)", recorder.Code, recorder.Body.String())
	}
	if code := decodeErrorCode(t, recorder); code != "feedback.not_found" {
		t.Fatalf("code = %q, want feedback.not_found", code)
	}
	if fake.handledID != "fb-absent" || fake.handledActor != "admin-1" {
		t.Fatalf("forwarded id=%q actor=%q", fake.handledID, fake.handledActor)
	}
}

func TestAdminFeedbackByID_ForwardsTheTriageDecision(t *testing.T) {
	note := "已修复"
	fake := &fakeFeedback{handleResult: api.Feedback{
		ID: "fb-1", UserID: "user-2", Status: api.StatusResolved, AdminNote: note, HandledBy: "admin-1",
	}}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodPatch, "/admin/feedback/fb-1",
		`{"status":"resolved","admin_note":"已修复"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	if fake.handledInput.Status != api.StatusResolved {
		t.Fatalf("status forwarded = %q", fake.handledInput.Status)
	}
	if fake.handledInput.AdminNote == nil || *fake.handledInput.AdminNote != note {
		t.Fatalf("admin_note forwarded = %v, want %q", fake.handledInput.AdminNote, note)
	}
}

func TestFeedbackRoute_UnknownPathIs404(t *testing.T) {
	handler := newTestHandler(t, &fakeFeedback{})
	recorder := serveFeedbackRequest(handler, http.MethodGet, "/feedback", "")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}
