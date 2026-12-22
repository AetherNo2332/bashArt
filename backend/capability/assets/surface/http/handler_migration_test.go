package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"bashart/backend/capability/assets/api"
)

// The migration admin surface forwards the list/backfill/retry triggers to the
// MigrationAdmin port; these tests pin the wire contract (status codes, filter
// projection, payload shape) and the 401/403/404/405 routing.

func TestAdmin_MigrationListForwardsFilter(t *testing.T) {
	services := &fakeAdminServices{
		migrationPage: api.MigrationPage{
			Items: []api.MigrationJob{{ID: "m1", ResourceID: "r1", Status: "failed"}},
			Total: 1, Page: 1, PageSize: 20,
		},
	}
	handler := newAdminHandler(t, services)

	req := adminRequest(http.MethodGet, "/assets/admin/migrations?status=failed&resource_id=r1&source_location_id=loc1&target_location_id=loc2&page=1&page_size=20", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := services.migrationFilter
	if got.Status != "failed" || got.ResourceID != "r1" || got.SourceLocationID != "loc1" || got.TargetLocationID != "loc2" ||
		got.Page != 1 || got.PageSize != 20 {
		t.Fatalf("filter = %+v", got)
	}
	var body struct {
		Page api.MigrationPage `json:"page"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Page.Total != 1 || body.Page.Page != 1 || body.Page.PageSize != 20 || len(body.Page.Items) != 1 || body.Page.Items[0].ID != "m1" {
		t.Fatalf("body = %+v", body.Page)
	}
}

func TestAdmin_MigrationBackfillEnqueuesCandidates(t *testing.T) {
	services := &fakeAdminServices{migrationEnqueued: 4, migrationSkipped: 1}
	handler := newAdminHandler(t, services)

	body := []byte(`{"target_location_id":"loc2","limit":5}`)
	req := adminRequest(http.MethodPost, "/assets/admin/migrations/backfill", body)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if services.backfillTarget != "loc2" || services.backfillLimit != 5 {
		t.Fatalf("backfill target/limit = %q/%d", services.backfillTarget, services.backfillLimit)
	}
	var parsed struct {
		Enqueued int `json:"enqueued"`
		Skipped  int `json:"skipped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if parsed.Enqueued != 4 || parsed.Skipped != 1 {
		t.Fatalf("body = %+v", parsed)
	}
}

func TestAdmin_MigrationBackfillRejectsEmptyTarget(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)

	body := []byte(`{"target_location_id":"","limit":5}`)
	req := adminRequest(http.MethodPost, "/assets/admin/migrations/backfill", body)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if services.backfillTarget != "" {
		t.Fatalf("backfill reached the port: %q", services.backfillTarget)
	}
}

func TestAdmin_MigrationRetryResetsFailedJob(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)

	req := adminRequest(http.MethodPost, "/assets/admin/migrations/m1/retry", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(services.retryCalls) != 1 || services.retryCalls[0] != "m1" {
		t.Fatalf("retry calls = %+v", services.retryCalls)
	}
	var parsed struct {
		Retried string `json:"retried"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if parsed.Retried != "m1" {
		t.Fatalf("body = %+v", parsed)
	}
}

func TestAdmin_MigrationRoutesRejectWrongMethodAndUnknownPath(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)

	// GET on the retry route: method mismatch 405.
	req := adminRequest(http.MethodGet, "/assets/admin/migrations/m1/retry", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status = %d, want 405", rec.Code)
	}

	// Unknown route shape under migrations: 404.
	req = adminRequest(http.MethodPost, "/assets/admin/migrations/m1/other", nil)
	rec = httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown path status = %d, want 404", rec.Code)
	}
}

func TestAdmin_MigrationListRejectsUnauthenticatedAndNonAdmin(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)

	req := httptest.NewRequest(http.MethodGet, "/assets/admin/migrations", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/assets/admin/migrations", nil)
	req.Header.Set("X-User-ID", "u1")
	rec = httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", rec.Code)
	}
}
