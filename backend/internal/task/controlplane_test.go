package task

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const controlTestTargetKind = identity.ResourceKind("canvas")

// controlTestAuthorizer grants a target only to the owner recorded in the
// principal, simulating an authz-minted grant. Any other owner is denied.
type controlTestAuthorizer struct {
	owners map[string]string
}

func (a controlTestAuthorizer) Authorize(_ context.Context, principal identity.Principal, capability identity.Capability, target identity.ResourceRef) (identity.Grant, error) {
	if a.owners[target.ID] != principal.Owner.ID {
		return identity.Grant{}, errors.New("not the target owner")
	}
	return identity.Grant{
		ID: "grant-" + target.ID, Subject: principal.Subject(), Owner: principal.Owner, Target: target,
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        7, ExpiresAt: time.Now().Add(time.Hour),
	}, nil
}

func controlTestService(t *testing.T) (*ControlService, *gorm.DB) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "control.db") + "?_busy_timeout=5000&_journal_mode=WAL"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}, &model.TaskControlBinding{}, &model.TaskIdempotency{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	registry := authz.NewRegistry()
	if err := registry.RegisterTarget(controlTestTargetKind, controlTestAuthorizer{owners: map[string]string{
		"canvas-a": "user-a", "canvas-b": "user-b",
	}}); err != nil {
		t.Fatal(err)
	}
	service, err := NewControlService(ControlOptions{Repository: repository.New(db), Targets: registry, LeaseTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return service, db
}

func controlTestPrincipal(userID string) identity.Principal {
	return identity.Principal{
		ID: userID, OwnerID: userID,
		Actor:        identity.ActorRef{Kind: identity.ActorUser, ID: userID},
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: userID},
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
	}
}

func controlTestSubmission(targetID, operation string) Submission {
	return Submission{
		Kind: "canvas_text", Target: TargetRef{Kind: controlTestTargetKind, ID: targetID}, Consumer: "canvas",
		Spec:        Spec{Operation: "generate", Prompt: "hello"},
		Idempotency: IdempotencyKey{OperationID: operation, ClientID: "client-1"},
	}
}

func TestControlSubmitRejectsForeignTargetWithoutWriting(t *testing.T) {
	service, db := controlTestService(t)
	if _, err := service.Submit(context.Background(), controlTestPrincipal("user-a"), controlTestSubmission("canvas-b", "op-1")); !errors.Is(err, ErrTargetUnauthorized) {
		t.Fatalf("foreign target submission = %v, want ErrTargetUnauthorized", err)
	}
	for _, table := range []any{&model.Task{}, &model.TaskControlBinding{}, &model.TaskIdempotency{}} {
		var count int64
		if err := db.Model(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("rejected submission wrote %T: count=%d err=%v", table, count, err)
		}
	}
}

func TestControlSubmitRejectsUnregisteredTarget(t *testing.T) {
	service, db := controlTestService(t)
	submission := controlTestSubmission("canvas-a", "op-1")
	submission.Target.Kind = "unregistered"
	if _, err := service.Submit(context.Background(), controlTestPrincipal("user-a"), submission); !errors.Is(err, ErrTargetUnauthorized) {
		t.Fatalf("unregistered target = %v, want ErrTargetUnauthorized", err)
	}
	var count int64
	if err := db.Model(&model.Task{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("unregistered target wrote tasks: %d %v", count, err)
	}
}

func TestControlSubmitRejectsEmptyPrincipal(t *testing.T) {
	service, _ := controlTestService(t)
	if _, err := service.Submit(context.Background(), identity.Principal{}, controlTestSubmission("canvas-a", "op-1")); !errors.Is(err, ErrPrincipalRequired) {
		t.Fatalf("empty principal = %v, want ErrPrincipalRequired", err)
	}
}

func TestControlSubmitIdempotentReplayAndSameOperationAcrossOwners(t *testing.T) {
	service, db := controlTestService(t)
	first, err := service.Submit(context.Background(), controlTestPrincipal("user-a"), controlTestSubmission("canvas-a", "shared-op"))
	if err != nil || first.Replayed {
		t.Fatalf("first submit = %+v %v", first, err)
	}
	replay, err := service.Submit(context.Background(), controlTestPrincipal("user-a"), controlTestSubmission("canvas-a", "shared-op"))
	if err != nil || !replay.Replayed || replay.TaskID != first.TaskID {
		t.Fatalf("replay = %+v %v", replay, err)
	}
	other, err := service.Submit(context.Background(), controlTestPrincipal("user-b"), controlTestSubmission("canvas-b", "shared-op"))
	if err != nil || other.Replayed || other.TaskID == first.TaskID {
		t.Fatalf("cross-owner same operation = %+v %v", other, err)
	}
	var tasks int64
	if err := db.Model(&model.Task{}).Count(&tasks).Error; err != nil || tasks != 2 {
		t.Fatalf("task count = %d %v", tasks, err)
	}
}

func TestControlSubmitSameKeyDifferentFingerprintRejected(t *testing.T) {
	service, _ := controlTestService(t)
	if _, err := service.Submit(context.Background(), controlTestPrincipal("user-a"), controlTestSubmission("canvas-a", "op-1")); err != nil {
		t.Fatal(err)
	}
	changed := controlTestSubmission("canvas-a", "op-1")
	changed.Spec.Prompt = "different"
	if _, err := service.Submit(context.Background(), controlTestPrincipal("user-a"), changed); !errors.Is(err, ErrSubmissionRejected) {
		t.Fatalf("different fingerprint = %v, want ErrSubmissionRejected", err)
	}
}

func TestControlCrossOwnerGetCancelRetryDenied(t *testing.T) {
	service, db := controlTestService(t)
	handle, err := service.Submit(context.Background(), controlTestPrincipal("user-a"), controlTestSubmission("canvas-a", "op-1"))
	if err != nil {
		t.Fatal(err)
	}
	intruder := controlTestPrincipal("user-b")
	if _, err := service.Get(context.Background(), intruder, handle.TaskID); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("cross-owner get = %v", err)
	}
	if err := service.Cancel(context.Background(), intruder, handle.TaskID); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("cross-owner cancel = %v", err)
	}
	if err := service.Retry(context.Background(), intruder, handle.TaskID); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("cross-owner retry = %v", err)
	}
	var status model.TaskStatus
	if err := db.Model(&model.Task{}).Where("id = ?", handle.TaskID).Select("status").Scan(&status).Error; err != nil {
		t.Fatal(err)
	}
	if status != model.TaskStatusQueued {
		t.Fatalf("cross-owner cancel changed status to %s", status)
	}
}

func TestControlOwnerCancelAndList(t *testing.T) {
	service, _ := controlTestService(t)
	handle, err := service.Submit(context.Background(), controlTestPrincipal("user-a"), controlTestSubmission("canvas-a", "op-1"))
	if err != nil {
		t.Fatal(err)
	}
	page, err := service.List(context.Background(), controlTestPrincipal("user-a"), Filter{})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != handle.TaskID {
		t.Fatalf("owner list = %+v %v", page, err)
	}
	if err := service.Cancel(context.Background(), controlTestPrincipal("user-a"), handle.TaskID); err != nil {
		t.Fatal(err)
	}
	view, err := service.Get(context.Background(), controlTestPrincipal("user-a"), handle.TaskID)
	if err != nil || view.Status != StatusCancelled {
		t.Fatalf("cancel result = %+v %v", view, err)
	}
}

func TestControlSubscribeReturnsStableError(t *testing.T) {
	service, _ := controlTestService(t)
	if _, err := service.Subscribe(context.Background(), controlTestPrincipal("user-a"), Filter{}); !errors.Is(err, ErrSubscribeUnavailable) {
		t.Fatalf("subscribe = %v, want ErrSubscribeUnavailable", err)
	}
}

func TestControlLeaseClaimAndFencing(t *testing.T) {
	service, db := controlTestService(t)
	handle, err := service.Submit(context.Background(), controlTestPrincipal("user-a"), controlTestSubmission("canvas-a", "op-1"))
	if err != nil {
		t.Fatal(err)
	}
	lease, err := service.ClaimNext(context.Background(), "worker-1")
	if err != nil || lease == nil || lease.TaskID != handle.TaskID {
		t.Fatalf("claim = %+v %v", lease, err)
	}
	if _, err := service.TaskForExecution(context.Background(), *lease); err != nil {
		t.Fatalf("lease read failed: %v", err)
	}

	ownerMismatch := *lease
	ownerMismatch.Owner.ID = "user-b"
	if _, err := service.TaskForExecution(context.Background(), ownerMismatch); !errors.Is(err, ErrLeaseNotHeld) {
		t.Fatalf("owner mismatch = %v", err)
	}
	epochMismatch := *lease
	epochMismatch.Epoch++
	if _, err := service.TaskForExecution(context.Background(), epochMismatch); !errors.Is(err, ErrLeaseNotHeld) {
		t.Fatalf("epoch mismatch = %v", err)
	}
	expired := *lease
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	if _, err := service.TaskForExecution(context.Background(), expired); !errors.Is(err, ErrLeaseExpiry) {
		t.Fatalf("expired lease = %v", err)
	}

	// A task without a control binding must never be claimed or leased.
	if err := db.Create(&model.Task{ID: "legacy-task", UserID: "user-a", Status: model.TaskStatusQueued, CreatedAt: time.Now().Add(-time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Task{}).Where("id = ?", handle.TaskID).Update("status", model.TaskStatusSucceeded).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := service.ClaimNext(context.Background(), "worker-1"); !errors.Is(err, repository.ErrTaskControlBindingMissing) {
		t.Fatalf("legacy claim = %v, want ErrTaskControlBindingMissing", err)
	}
}

func TestControlRetryReauthorizesTarget(t *testing.T) {
	service, db := controlTestService(t)
	handle, err := service.Submit(context.Background(), controlTestPrincipal("user-a"), controlTestSubmission("canvas-a", "op-1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Task{}).Where("id = ?", handle.TaskID).Update("status", model.TaskStatusFailed).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.Retry(context.Background(), controlTestPrincipal("user-a"), handle.TaskID); err != nil {
		t.Fatalf("owner retry failed: %v", err)
	}
	view, err := service.Get(context.Background(), controlTestPrincipal("user-a"), handle.TaskID)
	if err != nil || view.Status != StatusQueued {
		t.Fatalf("retry status = %+v %v", view, err)
	}
}
