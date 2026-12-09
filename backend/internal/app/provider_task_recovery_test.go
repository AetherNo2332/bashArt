package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/correlation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestProviderTaskRecoveryContextSurvivesClientCancellation(t *testing.T) {
	type contextKey string
	parent, cancelParent := context.WithCancel(context.WithValue(context.Background(), contextKey("trace"), "trace-1"))
	cancelParent()

	recovery, cancelRecovery := providerTaskRecoveryContext(parent)
	defer cancelRecovery()
	if recovery.Err() != nil {
		t.Fatalf("recovery context inherited cancellation: %v", recovery.Err())
	}
	if recovery.Value(contextKey("trace")) != "trace-1" {
		t.Fatal("recovery context did not preserve request values")
	}
	if _, ok := recovery.Deadline(); !ok {
		t.Fatal("recovery context has no bounded deadline")
	}
}

func TestSettleRecoveredBillingIsIdempotent(t *testing.T) {
	tests := []struct {
		name        string
		status      model.BillingStatus
		wantSettle  int
		wantRestore int
	}{
		{name: "settled", status: model.BillingStatusSettled},
		{name: "running", status: model.BillingStatusRunning, wantSettle: 1},
		{name: "refunded", status: model.BillingStatusRefunded, wantRestore: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &taskBillingRepositoryStub{order: &model.BillingOrder{Status: tt.status}}
			svc := &Service{taskBillingCoordinator: newTaskBillingCoordinator(repo)}
			if err := svc.settleRecoveredBilling(&model.Task{BillingOrderID: "order-1"}, "provider-1"); err != nil {
				t.Fatalf("settleRecoveredBilling() error = %v", err)
			}
			if got := len(repo.settleCalls); got != tt.wantSettle {
				t.Fatalf("settle calls = %d, want %d", got, tt.wantSettle)
			}
			if got := len(repo.restoreCalls); got != tt.wantRestore {
				t.Fatalf("restore calls = %d, want %d", got, tt.wantRestore)
			}
		})
	}
}

func TestDownloadRemoteResourceEnforcesVideoImportBounds(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("ALL_PROXY", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/large" {
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("12345"))
			return
		}
		w.Header().Set("Content-Type", "video/mp4; charset=binary")
		_, _ = w.Write([]byte("video"))
	}))
	defer server.Close()

	payload, err := downloadRemoteResource(server.URL+"/video.mp4", 16)
	if err != nil {
		t.Fatalf("downloadRemoteResource() error = %v", err)
	}
	if payload.MimeType != "video/mp4" || string(payload.Data) != "video" {
		t.Fatalf("payload = %#v, want video/mp4 body", payload)
	}
	if _, err := downloadRemoteResource(server.URL+"/large", 5); err == nil || !strings.Contains(err.Error(), "远程资源必须小于") {
		t.Fatalf("oversized download error = %v", err)
	}
	if _, err := downloadRemoteResource("file:///tmp/video.mp4", 16); err == nil {
		t.Fatal("downloadRemoteResource() accepted a non-http URL")
	}
}

func TestAdminVideoRecoveryRequiresAdmin(t *testing.T) {
	service := &Service{}
	methods := map[string]func(*model.User) error{
		"query": func(actor *model.User) error {
			_, err := service.AdminQueryFailedVideoTask(context.Background(), actor, "log-1", "provider-1")
			return err
		},
		"url": func(actor *model.User) error {
			_, err := service.AdminRecoverVideoByURL(context.Background(), actor, "log-1", "https://example.com/video.mp4", "provider-1")
			return err
		},
		"batch": func(actor *model.User) error {
			_, err := service.AdminBatchQueryFailedVideoTasks(context.Background(), actor, []string{"log-1"})
			return err
		},
	}
	actors := map[string]*model.User{
		"anonymous":     nil,
		"ordinary user": {Role: model.UserRoleUser},
	}
	for actorName, actor := range actors {
		for methodName, invoke := range methods {
			t.Run(actorName+"/"+methodName, func(t *testing.T) {
				if err := invoke(actor); err == nil {
					t.Fatalf("recovery method %q accepted %s actor", methodName, actorName)
				}
			})
		}
	}
}

func TestRetryableProtocolMediaDownload(t *testing.T) {
	for _, err := range []error{
		errors.New("net/http: TLS handshake timeout"),
		errors.New("read: connection reset by peer"),
		errors.New("unexpected EOF"),
	} {
		if !retryableProtocolMediaDownload(err) {
			t.Fatalf("retryableProtocolMediaDownload(%v) = false", err)
		}
	}
	for _, err := range []error{context.Canceled, context.DeadlineExceeded, errors.New("HTTP 404")} {
		if retryableProtocolMediaDownload(err) {
			t.Fatalf("retryableProtocolMediaDownload(%v) = true", err)
		}
	}
}

func newProviderRecoveryTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db := newSQLiteTestDB(t)
	if err := db.AutoMigrate(&model.ApiCallLog{}, &model.Task{}, &model.BillingOrder{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db), dataDir: t.TempDir()}, db
}

func seedProviderRecoveryLog(t *testing.T, db *gorm.DB, id string, capability string, taskID string) {
	t.Helper()
	if err := db.Create(&model.ApiCallLog{ID: id, UserID: "user-1", TaskID: taskID, Capability: capability, ProviderRequestID: "provider-" + id, CreatedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
}

func seedProviderRecoveryTask(t *testing.T, db *gorm.DB, id string, status model.TaskStatus) {
	t.Helper()
	if err := db.Create(&model.Task{ID: id, UserID: "user-1", Type: "canvas_video", Status: status, CreatedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestAdminQueryFailedVideoTaskJoinsAuditFailure(t *testing.T) {
	svc, db := newProviderRecoveryTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	seedProviderRecoveryLog(t, db, "audit-query-log", "video", "")
	if err := db.Migrator().DropTable(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}

	result, err := svc.AdminQueryFailedVideoTask(context.Background(), admin, "audit-query-log", "")
	if err == nil {
		t.Fatal("query succeeded without an audit write")
	}
	if result != nil {
		t.Fatalf("result = %+v, want nil", result)
	}
	if !strings.Contains(err.Error(), "AdminAuditEvent") && !strings.Contains(err.Error(), "audit") && !strings.Contains(err.Error(), "no such table") {
		t.Fatalf("audit failure not joined into returned error: %v", err)
	}
}

func TestAdminRecoverVideoByURLJoinsAuditFailure(t *testing.T) {
	svc, db := newProviderRecoveryTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	seedProviderRecoveryLog(t, db, "audit-url-log", "video", "audit-url-task")
	seedProviderRecoveryTask(t, db, "audit-url-task", model.TaskStatusSucceeded)
	if err := db.Migrator().DropTable(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}

	result, err := svc.AdminRecoverVideoByURL(context.Background(), admin, "audit-url-log", "https://example.org/video.mp4", "")
	if err == nil {
		t.Fatal("recovery succeeded without an audit write")
	}
	if !strings.Contains(err.Error(), "AdminAuditEvent") && !strings.Contains(err.Error(), "audit") && !strings.Contains(err.Error(), "no such table") {
		t.Fatalf("audit failure not joined into returned error: %v", err)
	}
	if result == nil {
		t.Fatal("business result discarded when only the audit write failed")
	}
}

func TestAdminRecoverVideoByURLAuditUsesCorrelationAndRedactsURL(t *testing.T) {
	svc, db := newProviderRecoveryTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	seedProviderRecoveryLog(t, db, "correlated-url-log", "video", "correlated-url-task")
	seedProviderRecoveryTask(t, db, "correlated-url-task", model.TaskStatusSucceeded)
	ctx := correlation.WithRequest(context.Background(), correlation.IDs{RequestID: "req-recovery-1", TraceID: "trace-recovery-1"})

	if _, err := svc.AdminRecoverVideoByURL(ctx, admin, "correlated-url-log", "https://user:password@example.org/video.mp4?token=url-secret", ""); err != nil {
		t.Fatal(err)
	}
	var event model.AdminAuditEvent
	if err := db.Where("action = ? AND target_id = ?", "api_log.recover_video_url", "correlated-url-log").First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(event.MetadataJSON, `"audit_request_id":"req-recovery-1"`) || !strings.Contains(event.MetadataJSON, `"audit_trace_id":"trace-recovery-1"`) {
		t.Fatalf("audit correlation missing: %s", event.MetadataJSON)
	}
	for _, leaked := range []string{"password", "url-secret", "example.org"} {
		if strings.Contains(event.MetadataJSON, leaked) {
			t.Fatalf("audit leaked %q: %s", leaked, event.MetadataJSON)
		}
	}
}

func TestAdminBatchQueryFailedVideoTasksRedactsItemAndAuditErrors(t *testing.T) {
	svc, db := newProviderRecoveryTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	seedProviderRecoveryLog(t, db, "batch-text-log", "text", "")
	if err := db.Migrator().DropTable(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}

	result, err := svc.AdminBatchQueryFailedVideoTasks(context.Background(), admin, []string{"batch-text-log", "missing-log"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Errors) == 0 {
		t.Fatal("batch did not report audit failures")
	}
	for _, item := range result.Items {
		if strings.Contains(item.Error, "https://") || strings.Contains(item.Error, "token=") || strings.Contains(item.Error, "no such table") {
			t.Fatalf("batch item leaked sensitive error text: %q", item.Error)
		}
	}
	for _, entry := range result.Errors {
		if strings.Contains(entry, "https://") || strings.Contains(entry, "token=") {
			t.Fatalf("batch audit error leaked sensitive text: %q", entry)
		}
	}
}

func TestRecoveryBatchErrorTextRedactsURLsAndSecrets(t *testing.T) {
	got := recoveryBatchErrorText(errors.New("request https://user:password@example.org/v1?token=abc failed with api_key=xyz"))
	for _, leaked := range []string{"password", "example.org", "token=abc", "api_key=xyz"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("batch error leaked %q: %s", leaked, got)
		}
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("batch error missing placeholder: %s", got)
	}
}

func TestRecoveryAuditMetadataRoundTripsJSON(t *testing.T) {
	svc, db := newProviderRecoveryTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	seedProviderRecoveryLog(t, db, "metadata-log", "video", "metadata-task")
	seedProviderRecoveryTask(t, db, "metadata-task", model.TaskStatusSucceeded)
	ctx := correlation.WithRequest(context.Background(), correlation.IDs{RequestID: "req-metadata", TraceID: "trace-metadata"})

	if _, err := svc.AdminQueryFailedVideoTask(ctx, admin, "metadata-log", "provider-supplied"); err != nil {
		t.Fatal(err)
	}
	var event model.AdminAuditEvent
	if err := db.Where("action = ? AND target_id = ?", "api_log.query_provider_task", "metadata-log").First(&event).Error; err != nil {
		t.Fatal(err)
	}
	var metadata map[string]any
	if err := json.Unmarshal([]byte(event.MetadataJSON), &metadata); err != nil {
		t.Fatalf("audit metadata is not JSON: %v %s", err, event.MetadataJSON)
	}
	if metadata["apiCallLogId"] != "metadata-log" || metadata["outcome"] != "succeeded" {
		t.Fatalf("audit metadata = %+v", metadata)
	}
}
