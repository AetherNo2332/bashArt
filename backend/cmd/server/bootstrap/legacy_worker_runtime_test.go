package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

func TestZeroHostSharesWorkerAndDispatcher(t *testing.T) {
	svc := &Host{}
	worker := svc.Process.Worker()
	worker.Start()
	defer worker.Stop(context.Background())
	svc.Process.Wake()
	select {
	case <-svc.Process.WakeChannel():
	default:
		t.Fatal("dispatcher lost wake before first receive")
	}
	svc.Process.BeginDrain()
	if !worker.IsDraining() || svc.Process.Worker() != worker {
		t.Fatal("drain did not reach the original worker")
	}
}

func TestTaskWritesAreRejectedDuringDrain(t *testing.T) {
	svc, _ := newTimelineTaskTestService(t)
	runtime := svc.Process.Worker()
	runtime.Start()
	runtime.BeginDrain()

	if _, err := svc.CreateTask("user-1", CreateTaskRequest{}); !isAppErrorStatus(err, 503) {
		t.Fatalf("CreateTask during drain error = %v, want 503", err)
	}
	if _, err := svc.RetryTask("user-1", "task-1"); !isAppErrorStatus(err, 503) {
		t.Fatalf("RetryTask during drain error = %v, want 503", err)
	}
}

func isAppErrorStatus(err error, status int) bool {
	var appErr *AppError
	return errors.As(err, &appErr) && appErr.Status == status
}

func TestPlatformSharedInstanceConcurrentAccess(t *testing.T) {
	initialized, _ := newFeatureAvailabilityTestService(t)
	for name, svc := range map[string]*Host{"initialized": initialized, "lazy": {}} {
		t.Run(name, func(t *testing.T) {
			instances := make(chan *platform.Service, 32)
			var workers sync.WaitGroup
			for range cap(instances) {
				workers.Add(1)
				go func() {
					defer workers.Done()
					instances <- svc.Platform()
				}()
			}
			workers.Wait()
			close(instances)
			want := svc.Platform()
			if want == nil {
				t.Fatal("platform instance must be available")
			}
			for instance := range instances {
				if instance != want {
					t.Fatal("HTTP and background consumers must share one platform instance")
				}
			}
		})
	}
}

func TestPlatformSharedPolicyUpdatesInvalidateWarmCachesAndAudit(t *testing.T) {
	svc, db := newFeatureAvailabilityTestService(t)
	reader, writer := svc.Platform(), svc.Platform()
	ctx := context.Background()
	before, err := reader.Snapshot(ctx, platform.SnapshotCached)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.RuntimeConcurrencySetting(); err != nil {
		t.Fatal(err)
	}
	actor := &model.User{ID: "admin-shared-policy", Role: model.UserRoleAdmin}
	updated := before.Runtime
	updated.Task.ActiveTaskLimit++
	if _, err := writer.UpdateRuntimePolicySetting(actor, updated); err != nil {
		t.Fatal(err)
	}
	snapshot, err := reader.Snapshot(ctx, platform.SnapshotCached)
	if err != nil || snapshot.Runtime.Task.ActiveTaskLimit != updated.Task.ActiveTaskLimit {
		t.Fatalf("updated cached snapshot = %+v, error=%v", snapshot.Runtime.Task, err)
	}
	concurrency, err := reader.RuntimeConcurrencySetting()
	if err != nil || concurrency.ActiveTaskLimit != updated.Task.ActiveTaskLimit {
		t.Fatalf("updated concurrency cache = %+v, error=%v", concurrency, err)
	}
	features := before.Features
	features.ShortDramaEnabled = !features.ShortDramaEnabled
	if _, err := writer.UpdateFeatureAvailability(actor, features); err != nil {
		t.Fatal(err)
	}
	snapshot, err = reader.Snapshot(ctx, platform.SnapshotCached)
	if err != nil || snapshot.Features.ShortDramaEnabled != features.ShortDramaEnabled {
		t.Fatalf("updated feature snapshot = %+v, error=%v", snapshot.Features, err)
	}
	if _, err := writer.ResetRuntimePolicySetting(actor); err != nil {
		t.Fatal(err)
	}
	snapshot, err = reader.Snapshot(ctx, platform.SnapshotCached)
	if err != nil || snapshot.Runtime.Task.ActiveTaskLimit != before.Runtime.Task.ActiveTaskLimit {
		t.Fatalf("reset cached snapshot = %+v, error=%v", snapshot.Runtime.Task, err)
	}
	concurrency, err = reader.RuntimeConcurrencySetting()
	if err != nil || concurrency.ActiveTaskLimit != before.Runtime.Task.ActiveTaskLimit {
		t.Fatalf("reset concurrency cache = %+v, error=%v", concurrency, err)
	}
	var events []model.AdminAuditEvent
	if err := db.Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	wantActions := map[string]string{
		"runtime_policy.update":       "runtime_policy",
		"runtime_policy.reset":        "runtime_policy",
		"feature_availability.update": "feature_availability",
	}
	if len(events) != len(wantActions) {
		t.Fatalf("audit events = %d, want %d", len(events), len(wantActions))
	}
	for _, event := range events {
		target, ok := wantActions[event.Action]
		if !ok || event.ActorUserID != actor.ID || event.TargetType != "system_setting" || event.TargetID != target {
			t.Fatalf("unexpected audit event = %+v", event)
		}
		var metadata map[string]json.RawMessage
		if err := json.Unmarshal([]byte(event.MetadataJSON), &metadata); err != nil {
			t.Fatal(err)
		}
		if len(metadata["before"]) == 0 || len(metadata["after"]) == 0 {
			t.Fatalf("audit must preserve before/after policy values: %s", event.MetadataJSON)
		}
		delete(wantActions, event.Action)
	}
}

func TestPlatformSharedHostRejectsUnauthorizedPolicyAccess(t *testing.T) {
	svc, db := newFeatureAvailabilityTestService(t)
	domain := svc.Platform()
	for _, actor := range []*model.User{nil, {ID: "ordinary-user", Role: model.UserRoleUser}} {
		wantStatus := 403
		if actor == nil {
			wantStatus = 401
		}
		operations := map[string]func() error{
			"read runtime": func() error {
				_, err := domain.AdminRuntimePolicySetting(actor)
				return err
			},
			"preview self use": func() error {
				_, err := domain.AdminSelfUseRuntimePolicy(actor)
				return err
			},
			"update runtime": func() error {
				_, err := domain.UpdateRuntimePolicySetting(actor, platform.DefaultRuntimePolicy())
				return err
			},
			"reset runtime": func() error {
				_, err := domain.ResetRuntimePolicySetting(actor)
				return err
			},
			"read features": func() error {
				_, err := domain.AdminFeatureAvailability(actor)
				return err
			},
			"update features": func() error {
				_, err := domain.UpdateFeatureAvailability(actor, platform.DefaultFeatureAvailability())
				return err
			},
		}
		for name, operation := range operations {
			if err := operation(); !isAppErrorStatus(err, wantStatus) {
				t.Fatalf("%s error = %v, want HTTP %d", name, err, wantStatus)
			}
		}
	}
	var settings, audits int64
	if err := db.Model(&model.SystemSetting{}).Count(&settings).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.AdminAuditEvent{}).Count(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if settings != 0 || audits != 0 {
		t.Fatalf("denied operations persisted settings=%d, audits=%d", settings, audits)
	}
}
