package bootstrap

import (
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/timelinestore"
	timelineapp "yingce/backend/internal/timeline/application"
)

func newTimelineRuntime(repo *repository.Repository, svc *Host, submit timelineapp.SubmissionPort) (*timelineapp.Service, error) {
	if repo == nil || svc == nil || svc.ResourceService == nil {
		return nil, timelineapp.ErrUnavailable
	}
	return timelineapp.New(timelinestore.New(repo), svc.ResourceService, submit, timelineapp.Effects{Draining: svc.Process.IsDraining,
		RequireTranscription: func() error { return svc.Platform().RequireFeature(platform.FeatureTimelineTranscription) },
		Policy:               func() error { _, err := svc.Platform().RuntimePolicy(); return err },
		Log:                  svc.ProjectLog})
}
