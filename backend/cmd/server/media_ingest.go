package main

import (
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func newAppService(repo *repository.Repository, dataDir string) *service.Service {
	svc := service.New(repo, dataDir)
	svc.ResponseInterceptionService = newResponseInterceptionRuntime(repo)
	origin := strings.TrimSpace(env("CANVAS_PUBLIC_BASE_URL", ""))
	svc.ConfigureMediaIngestor(assets.NewMediaIngestor(origin, 15*time.Minute))
	return svc
}
