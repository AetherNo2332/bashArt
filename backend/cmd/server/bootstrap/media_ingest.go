package bootstrap

import (
	"os"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/repository"
)

func newAppService(repo *repository.Repository, dataDir string) *Host {
	return New(repo, dataDir)
}

func configureHostFoundation(svc *Host, repo *repository.Repository) {
	svc.ResponseInterceptionService = newResponseInterceptionRuntime(repo)
	origin := strings.TrimSpace(os.Getenv("CANVAS_PUBLIC_BASE_URL"))
	svc.ConfigureMediaIngestor(assets.NewMediaIngestor(origin, 15*time.Minute))
}
