package bootstrap

import (
	"path/filepath"
	"testing"
	"yingce/backend/internal/database"
	"yingce/backend/internal/repository"
)

func newStep16SupportTestService(t *testing.T) (*repository.Repository, *Host, string) {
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
