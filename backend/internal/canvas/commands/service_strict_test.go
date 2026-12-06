package commands

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/database"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func strictCommandRepository(t *testing.T) *repository.Repository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "strict.db")+"?_busy_timeout=5000&_journal_mode=WAL"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	if err = db.AutoMigrate(&model.User{}, &model.CanvasProject{}); err != nil {
		t.Fatal(err)
	}
	if err = database.MigrateCanvasCommands(db); err != nil {
		t.Fatal(err)
	}
	return repository.New(db)
}

func TestNewServiceStrictRequiresRepositoryAndAuthorize(t *testing.T) {
	if _, err := NewServiceStrict(nil, ServiceOptions{Authorize: func(context.Context, *repository.Repository, identity.Principal, string, string) error { return nil }}); !errors.Is(err, ErrRepositoryRequired) {
		t.Fatalf("nil repository error = %v, want ErrRepositoryRequired", err)
	}
	repo := strictCommandRepository(t)
	if _, err := NewServiceStrict(repo, ServiceOptions{}); !errors.Is(err, ErrAuthorizeRequired) {
		t.Fatalf("missing authorize error = %v, want ErrAuthorizeRequired", err)
	}
	service, err := NewServiceStrict(repo, ServiceOptions{Authorize: func(context.Context, *repository.Repository, identity.Principal, string, string) error { return nil }})
	if err != nil || service == nil {
		t.Fatalf("strict construction = %v, %v", service, err)
	}
}

func TestPrincipalAllowsCanvasScopePrefersCapabilities(t *testing.T) {
	capabilityPrincipal := identity.Principal{ID: "u", OwnerID: "u", Capabilities: identity.NewCapabilitySet(identity.CapabilityRead)}
	if !principalAllowsCanvasScope(capabilityPrincipal, "canvas.read") {
		t.Fatal("read capability denied")
	}
	if principalAllowsCanvasScope(capabilityPrincipal, "canvas.write") {
		t.Fatal("write capability accepted from read-only snapshot")
	}
	capabilityPrincipal.Scopes = identity.OwnerScopes()
	if principalAllowsCanvasScope(capabilityPrincipal, "canvas.write") {
		t.Fatal("legacy scopes must not widen a capability snapshot")
	}
	legacy := identity.Principal{ID: "u", OwnerID: "u", Scopes: []string{"canvas.read"}}
	if !principalAllowsCanvasScope(legacy, "canvas.read") || principalAllowsCanvasScope(legacy, "canvas.write") {
		t.Fatal("legacy scope mapping changed")
	}
	if principalAllowsCanvasScope(identity.Principal{ID: "u", OwnerID: "u"}, "canvas.read") {
		t.Fatal("empty authority accepted")
	}
}
