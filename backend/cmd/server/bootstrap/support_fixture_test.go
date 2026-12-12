package bootstrap

import (
	"path/filepath"
	"sync"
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
	svc := New(repository.New(db), dataDir)
	t.Cleanup(func() { _ = svc.Close() })
	repo := svc.HostRepository()
	settings, err := newSettingsRuntime(repo, svc, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	svc.SettingsSecrets, svc.OSSSettings, svc.AgentSearchSettings = settings.Secrets, settings.OSS, settings.Search
	if err := composeFoundation(repo, svc, dataDir); err != nil {
		t.Fatal(err)
	}
	svc.ProjectRuntime, err = newProjectRuntime(repo, svc, &sync.Mutex{})
	if err != nil {
		t.Fatal(err)
	}
	if err := composeModelRuntime(repo, svc); err != nil {
		t.Fatal(err)
	}
	if err := composeChannelRuntime(repo, svc); err != nil {
		t.Fatal(err)
	}
	return repo, svc, dataDir
}
