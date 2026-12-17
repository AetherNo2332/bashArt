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

	"bashart/backend/modules/critique/api"
)

type stubService struct {
	startReq     api.StartReviewRequest
	lastCaller   api.Caller
	lastJobID    string
	lastReportID string
	lastKey      string
	lastSource   api.SourceRef
	err          error
	calls        []string
}

func (s *stubService) note(name string) { s.calls = append(s.calls, name) }

func (s *stubService) StartReview(ctx context.Context, caller api.Caller, req api.StartReviewRequest) (api.ReviewView, error) {
	s.note("start")
	s.lastCaller = caller
	s.startReq = req
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return api.ReviewView{Review: api.ReviewJob{ID: "job-1", OwnerUserID: caller.UserID, Status: api.ReviewRunning}}, nil
}

func (s *stubService) GetReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	s.note("get")
	s.lastCaller, s.lastJobID = caller, jobID
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return api.ReviewView{Review: api.ReviewJob{ID: jobID, OwnerUserID: caller.UserID}}, nil
}

func (s *stubService) SyncReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	s.note("sync")
	s.lastCaller, s.lastJobID = caller, jobID
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return api.ReviewView{Review: api.ReviewJob{ID: jobID, OwnerUserID: caller.UserID, Status: api.ReviewRunning}}, nil
}

func (s *stubService) CancelReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	s.note("cancel")
	s.lastCaller, s.lastJobID = caller, jobID
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return api.ReviewView{Review: api.ReviewJob{ID: jobID, Status: api.ReviewCanceled}}, nil
}

func (s *stubService) RetryReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	s.note("retry")
	s.lastCaller, s.lastJobID = caller, jobID
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return api.ReviewView{Review: api.ReviewJob{ID: jobID, Status: api.ReviewRunning}}, nil
}

func (s *stubService) Rereview(ctx context.Context, caller api.Caller, reportID, idempotencyKey string) (api.ReviewView, error) {
	s.note("rereview")
	s.lastCaller, s.lastReportID, s.lastKey = caller, reportID, idempotencyKey
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return api.ReviewView{Review: api.ReviewJob{ID: "job-2", Status: api.ReviewPending}}, nil
}

func (s *stubService) ListReviews(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReviewJob, error) {
	s.note("list-reviews")
	s.lastCaller, s.lastSource = caller, source
	if s.err != nil {
		return nil, s.err
	}
	return []api.ReviewJob{{ID: "job-1"}}, nil
}

func (s *stubService) GetReport(ctx context.Context, caller api.Caller, reportID string) (api.ReportView, error) {
	s.note("get-report")
	s.lastCaller, s.lastReportID = caller, reportID
	if s.err != nil {
		return api.ReportView{}, s.err
	}
	return api.ReportView{CritiqueReport: api.CritiqueReport{ID: reportID}}, nil
}

func (s *stubService) ListReports(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReportView, error) {
	s.note("list-reports")
	s.lastCaller, s.lastSource = caller, source
	if s.err != nil {
		return nil, s.err
	}
	return []api.ReportView{{CritiqueReport: api.CritiqueReport{ID: "rep-1"}}}, nil
}

func newTestHandler(t *testing.T, svc *stubService) *Handler {
	t.Helper()
	h, err := New(Deps{Service: svc, Principal: func(r *http.Request) (api.Caller, error) {
		user := r.Header.Get("X-User")
		if user == "" {
			return api.Caller{}, errors.New("no session")
		}
		return api.Caller{UserID: user}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func doRequest(h *Handler, method, path, user, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != "" {
		req.Header.Set("X-User", user)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHTTP_StartProgressReportHistoryRereviewCancelRetry(t *testing.T) {
	svc := &stubService{}
	h := newTestHandler(t, svc)
	body := `{"source":{"scope":{"type":"asset","id":"asset-1"},"object_id":"asset-1","kind":"image"},` +
		`"intent":{"goal":"更突出主体"},"idempotency_key":"req-1","max_charge_microcredits":500}`
	rec := doRequest(h, http.MethodPost, "/api/critique/reviews", "u1", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start status=%d body=%s", rec.Code, rec.Body.String())
	}
	if svc.startReq.Source.ObjectID != "asset-1" || svc.startReq.Intent.Goal != "更突出主体" ||
		svc.startReq.IdempotencyKey != "req-1" || svc.startReq.MaxChargeMicrocredits != 500 ||
		svc.lastCaller.UserID != "u1" {
		t.Fatalf("start request not forwarded: %+v caller=%+v", svc.startReq, svc.lastCaller)
	}
	if rec := doRequest(h, http.MethodGet, "/api/critique/reviews/job-1", "u1", ""); rec.Code != 200 {
		t.Fatalf("get review status=%d", rec.Code)
	}
	if svc.calls[len(svc.calls)-1] != "sync" || svc.lastJobID != "job-1" {
		t.Fatalf("GET review must sync: calls=%v job=%q", svc.calls, svc.lastJobID)
	}
	if rec := doRequest(h, http.MethodPost, "/api/critique/reviews/job-1/cancel", "u1", ""); rec.Code != 200 {
		t.Fatalf("cancel status=%d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPost, "/api/critique/reviews/job-1/retry", "u1", ""); rec.Code != 200 {
		t.Fatalf("retry status=%d", rec.Code)
	}
	if rec := doRequest(h, http.MethodGet, "/api/critique/reports/rep-1", "u1", ""); rec.Code != 200 {
		t.Fatalf("get report status=%d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPost, "/api/critique/reports/rep-1/recheck", "u1", `{"idempotency_key":"again-1"}`); rec.Code != http.StatusCreated {
		t.Fatalf("rereview status=%d body=%s", rec.Code, rec.Body.String())
	}
	if svc.lastReportID != "rep-1" || svc.lastKey != "again-1" {
		t.Fatalf("rereview forwarded report=%q key=%q", svc.lastReportID, svc.lastKey)
	}
	if rec := doRequest(h, http.MethodPost, "/api/critique/reports/rep-1/recheck", "u1", ""); rec.Code != http.StatusCreated {
		t.Fatalf("rereview without body status=%d", rec.Code)
	}
	query := "/api/critique/reports?scope_type=asset&scope_id=asset-1&object_id=asset-1"
	rec = doRequest(h, http.MethodGet, query, "u1", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"rep-1"`) ||
		svc.lastSource.Scope.Type != api.ScopeTypeAsset || svc.lastSource.ObjectID != "asset-1" ||
		svc.lastSource.Kind != api.SourceKindImage {
		t.Fatalf("list reports status=%d body=%s source=%+v", rec.Code, rec.Body.String(), svc.lastSource)
	}
	if rec := doRequest(h, http.MethodGet, "/api/critique/reviews?scope_type=asset&scope_id=asset-1&object_id=asset-1&version=3", "u1", ""); rec.Code != 200 {
		t.Fatalf("list reviews status=%d", rec.Code)
	}
	if svc.lastSource.Version != "3" {
		t.Fatalf("list reviews version = %q", svc.lastSource.Version)
	}
}

func TestHTTP_AuthStrictBodyAndSourceQuery(t *testing.T) {
	svc := &stubService{}
	h := newTestHandler(t, svc)
	if rec := doRequest(h, http.MethodPost, "/api/critique/reviews", "", "{}"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no auth status=%d", rec.Code)
	}
	if len(svc.calls) != 0 {
		t.Fatal("unauthenticated request reached the service")
	}
	rec := doRequest(h, http.MethodPost, "/api/critique/reviews", "u1", `{"source":{},"unknown":1}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "critique.json") {
		t.Fatalf("unknown field status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/critique/reports?scope_type=canvas&scope_id=c1&object_id=n1", "u1", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("canvas scope query status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/critique/reports", "u1", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing source query status=%d", rec.Code)
	}
	if rec := doRequest(h, http.MethodGet, "/api/critique/nope", "u1", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route status=%d", rec.Code)
	}
}

func TestHTTP_ClassifiedErrorMapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{fmt.Errorf("%w: source is missing", api.ErrSourceMissing), 404, "critique.source_missing"},
		{fmt.Errorf("%w: denied", api.ErrDenied), 403, "critique.denied"},
		{fmt.Errorf("%w: report x", api.ErrNotFound), 404, "critique.not_found"},
		{fmt.Errorf("%w: conflict", api.ErrConflict), 409, "critique.conflict"},
		{fmt.Errorf("%w: stale", api.ErrStale), 409, "critique.stale"},
		{fmt.Errorf("%w: rubric", api.ErrRubricMissing), 409, "critique.rubric_missing"},
		{fmt.Errorf("%w: invalid", api.ErrInvalid), 400, "critique.invalid"},
		{fmt.Errorf("%w: reviews.issues[0].location.box.x: must be between 0 and 1", api.ErrInvalidOutput), 422, "critique.invalid_output"},
		{fmt.Errorf("%w: task down", api.ErrUnavailable), 503, "critique.unavailable"},
		{errors.New("boom"), 500, "critique.error"},
	}
	for _, tc := range cases {
		svc := &stubService{err: tc.err}
		h := newTestHandler(t, svc)
		rec := doRequest(h, http.MethodGet, "/api/critique/reports/rep-1", "u1", "")
		if rec.Code != tc.status {
			t.Fatalf("%v: status=%d want %d body=%s", tc.err, rec.Code, tc.status, rec.Body.String())
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["code"] != tc.code {
			t.Fatalf("%v: code=%q want %q", tc.err, body["code"], tc.code)
		}
		if tc.code == "critique.invalid_output" && !strings.Contains(body["message"], "must be between 0 and 1") {
			t.Fatalf("invalid output message is not readable: %q", body["message"])
		}
	}
}
