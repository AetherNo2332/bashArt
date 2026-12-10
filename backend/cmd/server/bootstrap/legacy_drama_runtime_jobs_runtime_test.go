package bootstrap

import (
	"context"
	"io"
	"reflect"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type dramaIntegrationOptions struct {
	Service             *Host
	Repository          *repository.Repository
	Worker              drama.WorkerPort
	Coordinator         drama.CoordinatorPort
	FFmpegBinary        func() (string, error)
	ProbeAudio          func(context.Context, string) (bool, error)
	ResolveVoiceProfile func(string, string, string, string) (*model.VoiceProfile, error)
}

type dramaIntegrationJobs struct {
	options     dramaIntegrationOptions
	coordinator drama.CoordinatorPort
	tails       dramaIntegrationTailWorker
}

func missingDramaIntegrationDependency(v any) bool {
	if v == nil {
		return true
	}
	value := reflect.ValueOf(v)
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func:
		return value.IsNil()
	}
	return false
}

func newDramaIntegrationJobs(options dramaIntegrationOptions) (*dramaIntegrationJobs, error) {
	host := &dramaIntegrationJobs{options: options, coordinator: options.Coordinator}
	if err := host.ready(); err != nil {
		return nil, err
	}
	return host, nil
}

func (s *dramaIntegrationJobs) ready() error {
	if s == nil {
		return drama.ErrTaskControlUnavailable
	}
	options := s.options
	for _, v := range []any{options.Service, options.Repository, options.Worker, options.Coordinator, options.FFmpegBinary, options.ProbeAudio, options.ResolveVoiceProfile} {
		if missingDramaIntegrationDependency(v) {
			return drama.ErrTaskControlUnavailable
		}
	}
	if options.Service.ResourceService == nil || options.Service.AnalyticsApplication == nil || missingDramaIntegrationDependency(options.Service.ResourceStorageLocker()) {
		return drama.ErrTaskControlUnavailable
	}
	return validateDramaIntegrationWorker(options.Worker)
}

func validateDramaIntegrationWorker(worker drama.WorkerPort) error {
	if missingDramaIntegrationDependency(worker) {
		return drama.ErrTaskControlUnavailable
	}
	// A nonnil interface can wrap an adapter whose lifecycle was never wired.
	if host, ok := worker.(*dramaIntegrationWorker); ok {
		if host.worker == nil || host.wake == nil || host.dispatch == nil {
			return drama.ErrTaskControlUnavailable
		}
	}
	return nil
}

func (s *dramaIntegrationJobs) Ports() drama.JobPorts {
	return drama.JobPorts{Tails: s, Media: s, Canvas: s, Tasks: s}
}

func (s *dramaIntegrationJobs) OpenResource(userID, id string) (*model.Resource, io.ReadCloser, error) {
	if err := s.ready(); err != nil {
		return nil, nil, err
	}
	return s.options.Service.OpenResource(userID, id)
}
func (s *dramaIntegrationJobs) RepairResourceDimensions(ctx context.Context, resource *model.Resource) {
	if s.ready() != nil {
		return
	}
	s.options.Service.RepairResourceDimensions(ctx, resource)
}
func (s *dramaIntegrationJobs) RepairAssetDocument(asset *model.Asset, repair assets.AssetDocumentRepair) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	return s.options.Service.RepairAssetDocument(asset, repair)
}
func (s *dramaIntegrationJobs) LinkAssetToProject(asset *model.Asset, projectID string, now time.Time) error {
	if err := s.ready(); err != nil {
		return err
	}
	position, err := s.options.Repository.NextProjectAssetPosition(projectID, "")
	if err != nil {
		return err
	}
	_, err = s.options.Repository.LinkProjectAsset(asset, nil, &model.ProjectAssetLink{ID: kernel.NewID(), ProjectID: projectID, AssetID: asset.ID, Position: position, CreatedAt: now})
	return err
}
func (s *dramaIntegrationJobs) ResolveVoiceProfile(owner, profileID, resourceID, name string) (*model.VoiceProfile, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.options.ResolveVoiceProfile(owner, profileID, resourceID, name)
}
func (s *dramaIntegrationJobs) ActiveTaskLimit() (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	policy, err := s.options.Service.Platform().RuntimePolicy()
	return policy.Task.ActiveTaskLimit, err
}
