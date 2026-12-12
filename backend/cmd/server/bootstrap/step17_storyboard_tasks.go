package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/repository"
)

func newStep17StoryboardTasks(svc *Host) func(*repository.Repository) (mediaflow.StoryboardTaskHost, error) {
	return func(repo *repository.Repository) (mediaflow.StoryboardTaskHost, error) {
		if svc == nil || repo == nil || svc.AgentCanvasCommandsForStore == nil || svc.AgentMediaForStore == nil {
			return nil, mediaflow.ErrUnavailable
		}
		return mediaflow.NewStoryboardTaskHost(repo, mediaflow.StoryboardTaskHooks{
			Commands:    svc.AgentCanvasCommandsForStore,
			Media:       svc.AgentMediaForStore,
			Reference:   (&step17MediaReferences{repo: repo}).Reference,
			Materialize: (&step17MediaStoryboard{repo: repo, svc: svc}).Materialize,
		})
	}
}
