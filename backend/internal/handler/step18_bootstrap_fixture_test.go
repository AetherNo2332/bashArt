package handler

import (
	"testing"

	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/repository"
)

// prepareHandlerDomains uses the production composition without importing main.
// It must run before domain calls, skill seeding or StartWorker. Prepare must be
// idempotent for the same Host/repository/dataDir: API registration can repeat it.
// Keep empty-host and deliberately missing-port tests out of this helper.
func prepareHandlerDomains(t *testing.T, host *bootstrap.Host, repo *repository.Repository, dataDir string) {
	t.Helper()
	if host == nil || repo == nil || dataDir == "" || host.HostRepository() != repo {
		t.Fatal("handler domain fixture requires the original host repository and data directory")
	}
	if err := bootstrap.Prepare(host, repo, dataDir); err != nil {
		t.Fatalf("prepare real handler domains: %v", err)
	}
	if host.TaskCenter == nil {
		t.Fatal("handler domain bootstrap did not install the real task center")
	}
	previous := taskCenterQuery
	ConfigureTaskCenter(host.TaskCenter)
	t.Cleanup(func() { ConfigureTaskCenter(previous) })
}
