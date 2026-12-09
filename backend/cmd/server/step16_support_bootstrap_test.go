package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"yingce/backend/internal/assets"
	libraryapp "yingce/backend/internal/assets/library/application"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/providercatalog"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	timelineapp "yingce/backend/internal/timeline/application"
)

func newStep16SupportTestService(t *testing.T) (*repository.Repository, *service.Service, string) {
	t.Helper()
	t.Setenv("REDIS_URL", "")
	t.Setenv("CANVAS_PROVIDER_CATALOG_DISABLED", "1")
	dataDir := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(dataDir, "support.db")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := newAppService(repository.New(db), dataDir)
	t.Cleanup(func() { _ = svc.Close() })
	repo := svc.HostRepository()
	settings, err := newStep14SettingsRuntime(repo, svc, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	svc.SettingsSecrets, svc.OSSSettings, svc.AgentSearchSettings = settings.Secrets, settings.OSS, settings.Search
	if err := prepareStep16Foundation(repo, svc, dataDir); err != nil {
		t.Fatal(err)
	}
	svc.ProjectRuntime, err = newStep15ProjectRuntime(repo, svc)
	if err != nil {
		t.Fatal(err)
	}
	if err := prepareStep14ModelDomain(repo, svc); err != nil {
		t.Fatal(err)
	}
	if err := prepareStep14ChannelDomain(repo, svc); err != nil {
		t.Fatal(err)
	}
	return repo, svc, dataDir
}

func TestStep16SupportRejectsMissingAuthorityWithoutPublishing(t *testing.T) {
	if err := prepareStep16Support(nil, nil, t.TempDir()); !errors.Is(err, libraryapp.ErrUnavailable) {
		t.Fatalf("missing host error = %v", err)
	}
	repo, svc, dataDir := newStep16SupportTestService(t)
	project := svc.ProjectRuntime
	svc.ProjectRuntime = nil
	if err := prepareStep16Support(repo, svc, dataDir); !errors.Is(err, libraryapp.ErrUnavailable) {
		t.Fatalf("missing project error = %v", err)
	}
	svc.ProjectRuntime = project
	if err := prepareStep16Support(&repository.Repository{}, svc, dataDir); !errors.Is(err, libraryapp.ErrUnavailable) {
		t.Fatalf("foreign repository error = %v", err)
	}
	channel := svc.ChannelRuntime
	svc.ChannelRuntime = nil
	if err := prepareStep16Support(repo, svc, dataDir); !errors.Is(err, channeladmin.ErrRuntimeUnavailable) {
		t.Fatalf("missing channel error = %v", err)
	}
	svc.ChannelRuntime = channel
	legacy := channel.Legacy
	channel.Legacy = nil
	if err := prepareStep16Support(repo, svc, dataDir); !errors.Is(err, channeladmin.ErrRuntimeUnavailable) {
		t.Fatalf("invalid channel owner error = %v", err)
	}
	channel.Legacy = legacy
	if svc.LibraryApplication != nil || svc.ProviderCatalogApplication != nil {
		t.Fatal("failed support composition published a partial graph")
	}
}

func TestStep16SupportInstallsRealOwnersAndRetainsThem(t *testing.T) {
	repo, svc, dataDir := newStep16SupportTestService(t)
	if err := prepareStep16Support(repo, svc, dataDir); err != nil {
		t.Fatal(err)
	}
	library, catalog := svc.LibraryApplication, svc.ProviderCatalogApplication
	if library == nil || catalog == nil {
		t.Fatal("support owners were not installed")
	}
	if svc.TimelineApplication != nil {
		t.Fatal("support bootstrap installed a timeline outside task composition")
	}
	if err := prepareStep16Support(repo, svc, dataDir); err != nil {
		t.Fatal(err)
	}
	if svc.LibraryApplication != library || svc.ProviderCatalogApplication != catalog {
		t.Fatal("support composition replaced an installed owner")
	}
	page, err := (handlerBoundaryAdapter{svc}).UserAssetsPage("owner", 1, 40, assets.UserAssetPageFilter{})
	if err != nil || page.Total != 0 || page.Assets == nil || page.KindCounts == nil {
		t.Fatalf("real library response = %+v, %v", page, err)
	}
	folder, err := library.CreateAssetFolder("owner", assets.CreateAssetFolderRequest{Name: "Support library"})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := repo.AssetFolderForUser("owner", folder.ID)
	if err != nil || stored == nil || stored.Name != folder.Name {
		t.Fatalf("library did not persist through the configured repository: %+v, %v", stored, err)
	}
	if _, err := library.UpdateAssetFolder("other", folder.ID, assets.UpdateAssetFolderRequest{Name: "Foreign edit"}); err == nil {
		t.Fatal("library allowed a foreign folder mutation")
	}
	view, err := svc.AdminProviderCatalog(context.Background(), &model.User{ID: "admin", Role: model.UserRoleAdmin}, false)
	if err != nil || view == nil || view.Source != providercatalog.SourceDisabled {
		t.Fatalf("real catalog response = %+v, %v", view, err)
	}
	if _, err := svc.AdminProviderCatalog(context.Background(), &model.User{ID: "user", Role: model.UserRoleUser}, false); err == nil {
		t.Fatal("catalog installation changed admin authorization")
	}
}

func TestStep16NotificationIdentityUsesInstalledAuthOwner(t *testing.T) {
	repo, svc, _ := newStep16SupportTestService(t)
	identity := step16NotificationIdentity{identity: svc.Auth()}
	if identity.identity == nil || identity.identity != svc.AuthApplication {
		t.Fatal("notification identity does not use the installed auth owner")
	}
	if err := identity.RecordRejectedLogin("verification", auth.LoginContext{}, 429); err != nil {
		t.Fatal(err)
	}
	rows, total, err := repo.LoginLogs(repository.LoginLogFilter{Method: "verification"}, 10, 0)
	if err != nil || total != 1 || len(rows) != 1 {
		t.Fatalf("rejected login was not persisted by auth: %+v, %d, %v", rows, total, err)
	}
	if err := identity.RequireAdmin(&model.User{ID: "user", Role: model.UserRoleUser}); err == nil {
		t.Fatal("notification adapter allowed a non-admin")
	}
}

func TestStep16SupportBoundariesRejectMissingOwners(t *testing.T) {
	for _, svc := range []*service.Service{nil, {}} {
		boundary := handlerBoundaryAdapter{Service: svc}
		if _, err := boundary.UserAssetsPage("owner", 1, 40, assets.UserAssetPageFilter{}); !errors.Is(err, libraryapp.ErrUnavailable) {
			t.Fatalf("library without owner = %v", err)
		}
		if _, err := boundary.PluginsRaw(); !errors.Is(err, pluginapp.ErrUnavailable) {
			t.Fatalf("plugins without owner = %v", err)
		}
		if _, err := boundary.CreateTimelineRenderTaskRaw("owner", []byte(`{}`)); !errors.Is(err, timelineapp.ErrUnavailable) {
			t.Fatalf("timeline without owner = %v", err)
		}
	}
	identity := step16NotificationIdentity{}
	if _, err := identity.CurrentUser("cookie"); !errors.Is(err, secret.ErrUnavailable) {
		t.Fatalf("notification identity without owner = %v", err)
	}
	if err := identity.RecordRejectedLogin("password", auth.LoginContext{}, 429); !errors.Is(err, secret.ErrUnavailable) {
		t.Fatalf("rejected login without owner = %v", err)
	}
	if err := identity.RequireAdmin(&model.User{ID: "admin", Role: model.UserRoleAdmin}); !errors.Is(err, secret.ErrUnavailable) {
		t.Fatalf("authorization without identity = %v", err)
	}
}
