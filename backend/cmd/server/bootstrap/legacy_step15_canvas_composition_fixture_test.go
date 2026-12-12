package bootstrap

import (
	"context"
	"yingce/backend/internal/canvas"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/repository"

	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

type legacyFixtureStep15CanvasMaterializer struct{ service *tasks.Service }

func (m legacyFixtureStep15CanvasMaterializer) MaterializeLeased(ctx context.Context, lease taskmod.ExecutionLease) error {
	if m.service == nil {
		return canvasadapter.ErrMaterializerMissing
	}
	return m.service.MaterializeLeased(ctx, lease)
}
func legacyFixtureNewStep15CanvasSubmitter(svc *Host, repo *repository.Repository) *legacyFixtureStep15CanvasSubmitter {
	return &legacyFixtureStep15CanvasSubmitter{svc: svc, repo: repo, enabled: func() bool {
		if svc == nil {
			return false
		}
		_, _, err := svc.CanvasCommandServicesStrict()
		return err == nil
	}}
}
func legacyFixtureNewCanvasLegacyRuntime(repo *repository.Repository, svc *Host, cs *commands.Service) (*canvas.Service, error) {
	if repo == nil || svc == nil || cs == nil || svc.Platform() == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return canvas.New(repo, legacyFixtureStep15CanvasHost{svc: svc, repo: repo, commands: cs}), nil
}
