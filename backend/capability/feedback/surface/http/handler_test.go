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
	deletedID    string
	deletedActor string
	deleteErr    error
	submitCalls  int
	myCalls      int
	adminCalls   int
	handleCalls  int
	deleteCalls  int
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

func (f *fakeFeedback) DeleteFeedback(_ context.Context, actor, id string) error {
	f.deleteCalls++
	f.deletedActor = actor
	f.deletedID = id
	return f.deleteErr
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
		ID: "fb-1", UserID: "user-1", UserName: "alice", UserEmail: "alice@example.com",
		Title: "导出失败", Content: "点了没反应", Contact: "telegram: alice",
		Kind: api.KindBug, Status: api.StatusPending, CreatedAt: at, UpdatedAt: at,
		AttachmentResourceIDs: []string{"res-1"},
	}}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodPost, "/api/feedback",
		`{"title":"导出失败","content":"点了没反应","kind":"bug","contact":"telegram: alice","attachment_resource_ids":["res-1"]}`)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %s)", recorder.Code, recorder.Body.String())
	}
	if fake.submitter != "user-1" {
		t.Fatalf("submitter = %q, want the resolved session user", fake.submitter)
	}
	if fake.submitted.Title != "导出失败" || fake.submitted.Kind != api.KindBug ||
		fake.submitted.Contact != "telegram: alice" || len(fake.submitted.AttachmentResourceIDs) != 1 {
		t.Fatalf("forwarded input = %+v", fake.submitted)
	}
	var created api.Feedback
	if err := json.Unmarshal(recorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.ID != "fb-1" || created.Status != api.StatusPending {
		t.Fatalf("created = %+v", created)
	}
	// The snapshot and contact facts are part of the wire DTO shape.
	var wire map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &wire); err != nil {
		t.Fatalf("decode wire body: %v", err)
	}
	for _, key := range []string{"user_name", "user_email", "contact"} {
		if _, ok := wire[key]; !ok {
			t.Fatalf("wire DTO is missing %s: %s", key, recorder.Body.String())
		}
	}
	if created.UserName != "alice" || created.UserEmail != "alice@example.com" || created.Contact != "telegram: alice" {
		t.Fatalf("created snapshot/contact = %+v", created)
	}
}

// TestSubmitFeedback_RejectsForgedSnapshotFields pins that the payload can
// neither carry the owner nor its identity facts: unknown body fields are
// refused, and the submitter never forwards a client-supplied name/email.
func TestSubmitFeedback_RejectsForgedSnapshotFields(t *testing.T) {
	fake := &fakeFeedback{}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodPost, "/api/feedback",
		`{"title":"导出失败","user_name":"attacker","user_email":"attacker@example.com"}`)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("forged snapshot status = %d, want 400 (body %s)", recorder.Code, recorder.Body.String())
	}
	if code := decodeErrorCode(t, recorder); code != "feedback.body" {
		t.Fatalf("code = %q, want feedback.body", code)
	}
	if fake.submitCalls != 0 {
		t.Fatalf("submitCalls = %d, want 0 (forged payload never reaches the submitter)", fake.submitCalls)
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
		{http.MethodDelete, "/admin/feedback/fb-1", ""},
	} {
		recorder := serveFeedbackRequest(handler, request.method, request.path, request.body)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf("%s %s status = %d, want 403", request.method, request.path, recorder.Code)
		}
		if code := decodeErrorCode(t, recorder); code != "feedback.forbidden" {
			t.Fatalf("%s %s code = %q, want feedback.forbidden", request.method, request.path, code)
		}
	}
	if fake.adminCalls != 0 || fake.handleCalls != 0 || fake.deleteCalls != 0 {
		t.Fatalf("adminCalls=%d handleCalls=%d deleteCalls=%d, want 0 (authorization runs first)",
			fake.adminCalls, fake.handleCalls, fake.deleteCalls)
	}
}

func TestAdminFeedback_ListsEveryRowUnderTheFilter(t *testing.T) {
	fake := &fakeFeedback{adminResult: api.FeedbackPage{
		Items: []api.Feedback{{ID: "fb-1", UserID: "user-2"}}, Total: 1, Page: 1, PageSize: 20,
	}}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodGet, "/admin/feedback?status=resolved&kind=bug&q=%E5%AF%BC%E5%87%BA", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	if fake.adminQuery.Status != "resolved" || fake.adminQuery.Kind != "bug" || fake.adminQuery.Page != 1 {
		t.Fatalf("query = %+v, want status resolved kind bug page 1", fake.adminQuery)
	}
	if fake.adminQuery.Keyword != "导出" {
		t.Fatalf("keyword = %q, want 导出", fake.adminQuery.Keyword)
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
	if fake.handledInput.Reply != nil {
		t.Fatalf("reply forwarded = %v, want nil (an absent field leaves the answer unchanged)", *fake.handledInput.Reply)
	}
}

func TestAdminFeedbackByID_ForwardsTheUserVisibleReply(t *testing.T) {
	fake := &fakeFeedback{handleResult: api.Feedback{ID: "fb-1", UserID: "user-1", Reply: "下一版修复"}}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodPatch, "/admin/feedback/fb-1",
		`{"status":"processing","reply":"下一版修复"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	if fake.handledInput.Reply == nil || *fake.handledInput.Reply != "下一版修复" {
		t.Fatalf("reply forwarded = %v, want 下一版修复", fake.handledInput.Reply)
	}

	// An explicit empty reply is forwarded as a non-nil empty string: that is the
	// clear-the-answer instruction, not "leave unchanged".
	serveFeedbackRequest(handler, http.MethodPatch, "/admin/feedback/fb-1", `{"status":"closed","reply":""}`)
	if fake.handledInput.Reply == nil || *fake.handledInput.Reply != "" {
		t.Fatalf("clearing reply forwarded = %v, want a non-nil empty string", fake.handledInput.Reply)
	}
}

func TestAdminFeedbackByID_RejectsAnOverlongReplyWith400(t *testing.T) {
	fake := &fakeFeedback{handleErr: api.ErrInvalidRequest}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodPatch, "/admin/feedback/fb-1",
		`{"status":"resolved","reply":"太长的答复"}`)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", recorder.Code, recorder.Body.String())
	}
	if code := decodeErrorCode(t, recorder); code != "feedback.invalid" {
		t.Fatalf("code = %q, want feedback.invalid", code)
	}
}

func TestAdminFeedbackByID_DeletesAndAnswers204(t *testing.T) {
	fake := &fakeFeedback{}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodDelete, "/admin/feedback/fb-1", "")
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %s)", recorder.Code, recorder.Body.String())
	}
	if body := recorder.Body.String(); body != "" {
		t.Fatalf("204 body = %q, want empty", body)
	}
	if fake.deletedID != "fb-1" || fake.deletedActor != "admin-1" {
		t.Fatalf("forwarded id=%q actor=%q", fake.deletedID, fake.deletedActor)
	}
	if fake.handleCalls != 0 {
		t.Fatalf("handleCalls = %d, want 0 (delete is not a triage write)", fake.handleCalls)
	}
}

func TestAdminFeedbackByID_DeletingAMissingRowIs404(t *testing.T) {
	fake := &fakeFeedback{deleteErr: api.ErrNotFound}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodDelete, "/admin/feedback/fb-absent", "")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body %s)", recorder.Code, recorder.Body.String())
	}
	if code := decodeErrorCode(t, recorder); code != "feedback.not_found" {
		t.Fatalf("code = %q, want feedback.not_found", code)
	}
}

func TestAdminFeedbackByID_RefusesAnUnsupportedMethod(t *testing.T) {
	fake := &fakeFeedback{}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodPost, "/admin/feedback/fb-1", `{}`)
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", recorder.Code)
	}
	if allow := recorder.Header().Get("Allow"); allow != "PATCH, DELETE" {
		t.Fatalf("Allow = %q, want %q", allow, "PATCH, DELETE")
	}
}

// TestMyFeedbacks_NeverLeaksTheAdminNote pins the caller-facing projection: the
// submitter sees the administrator's reply (and its stamp) but never the
// internal admin_note, even though both surfaces share one api.Feedback DTO.
func TestMyFeedbacks_NeverLeaksTheAdminNote(t *testing.T) {
	repliedAt := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	fake := &fakeFeedback{myResult: api.FeedbackPage{
		Items: []api.Feedback{{
			ID: "fb-1", UserID: "user-1", Title: "导出失败", Status: api.StatusResolved,
			AdminNote: "内部备注：怀疑前端缓存", Reply: "下一版修复", RepliedAt: &repliedAt,
			HandledBy: "admin-1",
		}},
		Total: 1, Page: 1, PageSize: 20,
	}}
	handler := newTestHandler(t, fake)

	recorder := serveFeedbackRequest(handler, http.MethodGet, "/api/feedback", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	if strings.Contains(body, "admin_note") || strings.Contains(body, "内部备注") {
		t.Fatalf("the caller listing leaked the internal note: %s", body)
	}
	var page api.FeedbackPage
	if err := json.Unmarshal(recorder.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode page: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].AdminNote != "" {
		t.Fatalf("items = %+v, want one row with an empty admin_note", page.Items)
	}
	if page.Items[0].Reply != "下一版修复" || page.Items[0].RepliedAt == nil {
		t.Fatalf("reply = %q replied_at = %v, want the answer forwarded to the submitter",
			page.Items[0].Reply, page.Items[0].RepliedAt)
	}
}

func TestFeedbackRoute_UnknownPathIs404(t *testing.T) {
	handler := newTestHandler(t, &fakeFeedback{})
	recorder := serveFeedbackRequest(handler, http.MethodGet, "/feedback", "")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}
