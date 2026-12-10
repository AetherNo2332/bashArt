package bootstrap

import (
	"sync/atomic"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func TestRuntimeConcurrencyCacheCachesAuthoritativePolicy(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	svc := &Host{repo: repository.New(db)}
	actor := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	var queries atomic.Int32
	if err := db.Callback().Query().Before("gorm:query").Register("policy-count", func(*gorm.DB) { queries.Add(1) }); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if _, err := svc.Platform().RuntimeConcurrencySetting(); err != nil {
			t.Fatal(err)
		}
	}
	if queries.Load() != 1 {
		t.Fatalf("concurrency reads hit DB %d times", queries.Load())
	}
	before := queries.Load()
	for range 2 {
		if _, err := svc.Platform().RuntimePolicy(); err != nil {
			t.Fatal(err)
		}
	}
	if queries.Load() != before {
		t.Fatalf("authoritative policy cache missed: queries=%d before=%d", queries.Load(), before)
	}
	policy := platform.DefaultRuntimePolicy()
	policy.Task.WorkerConcurrency = 7
	if _, err := svc.Platform().UpdateRuntimePolicySetting(actor, policy); err != nil {
		t.Fatal(err)
	}
	setting, err := svc.Platform().RuntimeConcurrencySetting()
	if err != nil || setting.WorkerConcurrency != 7 {
		t.Fatalf("save did not invalidate: %#v %v", setting, err)
	}
	if _, err := svc.Platform().ResetRuntimePolicySetting(actor); err != nil {
		t.Fatal(err)
	}
	setting, err = svc.Platform().RuntimeConcurrencySetting()
	if err != nil || setting.WorkerConcurrency != platform.DefaultRuntimePolicy().Task.WorkerConcurrency {
		t.Fatalf("reset did not invalidate: %#v %v", setting, err)
	}
}
