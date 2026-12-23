package http

// Admin outbox operational read-surface contract: the two job listings reuse
// the existing admin authentication, envelope and pagination style. The tests
// assert the forwarded filter and the projected page; the capability owns the
// outbox arbitration.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

func TestAdmin_OffloadJobsForwardsFilterAndPagination(t *testing.T) {
	base := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	services := &fakeAdminServices{
		offloadJobs: api.OffloadJobPage{
			Items: []api.OffloadJob{{
				ID: "off-1", ResourceID: "r1", UserID: "u1", Status: "pending",
				Attempts: 1, LastError: "", NextAttemptAt: base, CreatedAt: base, UpdatedAt: base,
			}},
			Total:    1,
			Page:     1,
			PageSize: 20,
		},
	}
	handler := newAdminHandler(t, services)

	req := adminRequest(http.MethodGet, "/assets/admin/offload-jobs?status=pending&page=1&page_size=20", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(services.jobFilters) != 1 {
		t.Fatalf("job filter calls = %d, want 1", len(services.jobFilters))
	}
	got := services.jobFilters[0]
	if got.Status != "pending" || got.Page != 1 || got.PageSize != 20 {
		t.Fatalf("filter = %+v", got)
	}

	var body struct {
		Items    []api.OffloadJob `json:"items"`
		Total    int64            `json:"total"`
		Page     int              `json:"page"`
		PageSize int              `json:"page_size"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Total != 1 || body.Page != 1 || body.PageSize != 20 || len(body.Items) != 1 || body.Items[0].ID != "off-1" {
		t.Fatalf("body = %+v", body)
	}
}

func TestAdmin_DeletionJobsForwardsFilterAndPagination(t *testing.T) {
	base := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	services := &fakeAdminServices{
		deletionJobs: api.DeletionJobPage{
			Items: []api.DeletionJob{{
				ID: "del-1", ResourceID: "r1", UserID: "u1", ObjectKey: "o1", Status: "failed",
				Attempts: 2, LastError: "boom", NextAttemptAt: base, CreatedAt: base, UpdatedAt: base,
			}},
			Total:    1,
			Page:     1,
			PageSize: 20,
		},
	}
	handler := newAdminHandler(t, services)

	req := adminRequest(http.MethodGet, "/assets/admin/deletion-jobs?status=failed&page=1&page_size=20", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(services.jobFilters) != 1 {
		t.Fatalf("job filter calls = %d, want 1", len(services.jobFilters))
	}
	got := services.jobFilters[0]
	if got.Status != "failed" || got.Page != 1 || got.PageSize != 20 {
		t.Fatalf("filter = %+v", got)
	}

	var body struct {
		Items    []api.DeletionJob `json:"items"`
		Total    int64             `json:"total"`
		Page     int               `json:"page"`
		PageSize int               `json:"page_size"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Total != 1 || body.Page != 1 || body.PageSize != 20 || len(body.Items) != 1 || body.Items[0].ID != "del-1" {
		t.Fatalf("body = %+v", body)
	}
}

func TestAdmin_JobsRejectUnauthenticatedAndNonAdmin(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)

	for _, target := range []string{"/assets/admin/offload-jobs", "/assets/admin/deletion-jobs"} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: unauthenticated status = %d, want 401", target, rec.Code)
		}

		req = httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("X-User-ID", "u1")
		rec = httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: non-admin status = %d, want 403", target, rec.Code)
		}
	}
	if len(services.jobFilters) != 0 {
		t.Fatalf("auth rejection reached the port: %d calls", len(services.jobFilters))
	}
}

func TestAdmin_JobsRejectInvalidPagination(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)

	for _, target := range []string{
		"/assets/admin/offload-jobs?page=abc",
		"/assets/admin/deletion-jobs?page_size=xyz",
	} {
		req := adminRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400", target, rec.Code)
		}
	}
	if len(services.jobFilters) != 0 {
		t.Fatalf("invalid pagination reached the port: %d calls", len(services.jobFilters))
	}
}
