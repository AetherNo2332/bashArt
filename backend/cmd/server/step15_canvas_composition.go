package main

import (
	"context"
	"yingce/backend/internal/canvas"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

type step15CanvasMaterializer struct{ service *tasks.Service }

func (m step15CanvasMaterializer) MaterializeLeased(ctx context.Context, lease taskmod.ExecutionLease) error {
	if m.service == nil {
		return canvasadapter.ErrMaterializerMissing
	}
	return m.service.MaterializeLeased(ctx, lease)
}
func newStep15CanvasSubmitter(svc *service.Service, repo *repository.Repository) *step15CanvasSubmitter {
	return &step15CanvasSubmitter{svc: svc, repo: repo, enabled: func() bool {
		if svc == nil {
			return false
		}
		_, _, err := svc.CanvasCommandServicesStrict()
		return err == nil
	}}
}
func newCanvasLegacyRuntime(repo *repository.Repository, svc *service.Service, cs *commands.Service) (*canvas.Service, error) {
	if repo == nil || svc == nil || cs == nil || svc.Platform() == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return canvas.New(repo, step15CanvasHost{svc: svc, repo: repo, commands: cs}), nil
}
