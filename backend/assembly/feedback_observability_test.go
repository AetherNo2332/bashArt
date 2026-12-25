package assembly_test

// Real SQLite round-trip for the two surfaces wired in this batch: the feedback
// capability (user submission, own listing, administrator triage and the
// attachment reference gate) and the read-only administrator performance
// snapshot. Both use the real composition root (BuildPlatform), real stores and
// real identity sessions, not test headers.

import (
	"encoding/json"
	"net/http"
	"testing"

	assetsapi "bashart/backend/capability/assets/api"
)

func TestPlatform_FeedbackRoundTripAndAttachmentReference(t *testing.T) {
	g := newPlatformTestGraph(t)
	ctx := g.ctx
	userID := g.user.UserID

	// One stored resource is attached by id; feedback never stores bytes or URLs.
	attachmentBytes := []byte("feedback-attachment-fixture")
	attachment, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "feedback-attachment-1", TotalSize: int64(len(attachmentBytes)),
		Kind: "image", ObjectKey: "feedback/attachment.png",
	}, attachmentBytes)
	if err != nil {
		t.Fatalf("upload feedback attachment: %v", err)
	}

	// ---------- submission ----------
	body, err := json.Marshal(map[string]any{
		"title":                   "Export button is missing",
		"content":                 "The drama export button does not appear.",
		"kind":                    "bug",
		"attachment_resource_ids": []string{attachment.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := g.request(http.MethodPost, "/api/feedback", g.user.Token, string(body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("submit feedback = %d %s, want 201", rec.Code, rec.Body.String())
	}
	var submitted struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &submitted); err != nil {
		t.Fatalf("decode submitted feedback: %v", err)
	}
	if submitted.ID == "" || submitted.Status != "pending" || submitted.UserID != userID {
		t.Fatalf("submitted feedback = %+v", submitted)
	}

	// An anonymous caller cannot submit or read.
	if rec := g.request(http.MethodGet, "/api/feedback", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous feedback list = %d, want 401", rec.Code)
	}

	// ---------- own listing is owner-scoped ----------
	var ownPage struct {
		Total int64 `json:"total"`
	}
	rec = g.request(http.MethodGet, "/api/feedback", g.user.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("own feedback list = %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ownPage); err != nil {
		t.Fatalf("decode own page: %v", err)
	}
	if ownPage.Total != 1 {
		t.Fatalf("own feedback total = %d, want 1", ownPage.Total)
	}
	rec = g.request(http.MethodGet, "/api/feedback", g.other.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("other feedback list = %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ownPage); err != nil {
		t.Fatalf("decode other page: %v", err)
	}
	if ownPage.Total != 0 {
		t.Fatalf("another account sees %d feedback rows, want 0", ownPage.Total)
	}

	// ---------- administrator listing and triage ----------
	if rec := g.request(http.MethodGet, "/admin/feedback", g.user.Token, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin feedback list = %d, want 403", rec.Code)
	}
	if rec := g.request(http.MethodGet, "/admin/feedback?status=pending", g.admin.Token, ""); rec.Code != http.StatusOK {
		t.Fatalf("admin feedback list = %d %s", rec.Code, rec.Body.String())
	}
	if rec := g.request(http.MethodPatch, "/admin/feedback/"+submitted.ID, g.user.Token, `{"status":"resolved"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin triage = %d, want 403", rec.Code)
	}
	rec = g.request(http.MethodPatch, "/admin/feedback/"+submitted.ID, g.admin.Token,
		`{"status":"resolved","admin_note":"fixed in the next build"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin triage = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var handled struct {
		Status    string `json:"status"`
		AdminNote string `json:"admin_note"`
		HandledBy string `json:"handled_by"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &handled); err != nil {
		t.Fatalf("decode handled feedback: %v", err)
	}
	if handled.Status != "resolved" || handled.AdminNote != "fixed in the next build" || handled.HandledBy != g.admin.UserID {
		t.Fatalf("handled feedback = %+v", handled)
	}

	// ---------- the attachment keeps its bytes until the row is cleared ----------
	deleted, err := g.graph.Slice1.Assets.DeleteResources(ctx, userID, []string{attachment.ID})
	if err != nil {
		t.Fatalf("delete feedback-referenced resource: %v", err)
	}
	if len(deleted.Deleted) != 0 || len(deleted.Referenced) != 1 || deleted.Referenced[0] != attachment.ID {
		t.Fatalf("delete feedback-referenced = %+v; want referenced only", deleted)
	}
	if _, err := g.objects.Read(ctx, attachment.ObjectKey); err != nil {
		t.Fatalf("feedback-referenced object bytes disappeared: %v", err)
	}
}

func TestPlatform_PerformanceSnapshotIsAdminOnlyAndReadOnly(t *testing.T) {
	g := newPlatformTestGraph(t)

	// A non-administrator cannot read the process axis.
	if rec := g.request(http.MethodGet, "/admin/system/performance/process", g.user.Token, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin process snapshot = %d, want 403", rec.Code)
	}
	if rec := g.request(http.MethodGet, "/admin/system/performance/process", "", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous process snapshot = %d, want 403", rec.Code)
	}

	// The process axis needs no external port, so it always answers.
	rec := g.request(http.MethodGet, "/admin/system/performance/process", g.admin.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin process snapshot = %d %s", rec.Code, rec.Body.String())
	}
	var process struct {
		CollectedAt string `json:"collected_at"`
		Process     struct {
			Goroutines int    `json:"goroutines"`
			GoVersion  string `json:"go_version"`
		} `json:"process"`
		Build struct {
			DatabaseDriver string `json:"database_driver"`
		} `json:"build"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &process); err != nil {
		t.Fatalf("decode process snapshot: %v", err)
	}
	if process.CollectedAt == "" || process.Process.Goroutines <= 0 || process.Process.GoVersion == "" {
		t.Fatalf("process snapshot = %+v", process)
	}
	if process.Build.DatabaseDriver != "sqlite" {
		t.Fatalf("build.database_driver = %q, want sqlite", process.Build.DatabaseDriver)
	}

	// This harness wires no Redis INFO source, so the full snapshot must fail
	// closed instead of reporting a fabricated empty Redis axis.
	rec = g.request(http.MethodGet, "/admin/system/performance", g.admin.Token, "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("full snapshot without a Redis probe = %d %s, want 503", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); body == "" {
		t.Fatal("full snapshot failure carries no classified body")
	}

	// Every route is read-only.
	if rec := g.request(http.MethodPost, "/admin/system/performance", g.admin.Token, "{}"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST performance snapshot = %d, want 405", rec.Code)
	}
}
