package bootstrap

import (
	"context"
	"io"
	"reflect"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/drama"
	dramastore "yingce/backend/internal/drama/store"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type dramaJobsOptions struct {
	Service             *Host
	Repository          *repository.Repository
	Worker              drama.WorkerPort
	Coordinator         drama.CoordinatorPort
	FFmpegBinary        func() (string, error)
	ProbeAudio          func(context.Context, string) (bool, error)
	ResolveVoiceProfile func(string, string, string, string) (*model.VoiceProfile, error)
}

// dramaJobsHost keeps the assembled typed adapters. It deliberately does not
// implement any JobPorts member itself: each capability has its own adapter and
// the domain validates the complete port set.
type dramaJobsHost struct {
	ports drama.JobPorts
}

func missingDramaJobDependency(v any) bool {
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

func newDramaJobsHost(options dramaJobsOptions) (*dramaJobsHost, error) {
	for _, v := range []any{options.Service, options.Repository, options.Worker, options.Coordinator, options.FFmpegBinary, options.ProbeAudio, options.ResolveVoiceProfile} {
		if missingDramaJobDependency(v) {
			return nil, drama.ErrTaskControlUnavailable
		}
	}
	if options.Service.ResourceService == nil || options.Service.AnalyticsApplication == nil || missingDramaJobDependency(options.Service.ResourceStorageLocker()) {
		return nil, drama.ErrTaskControlUnavailable
	}
	if err := validateDramaJobsWorker(options.Worker); err != nil {
		return nil, err
	}
	tasks, err := drama.NewJobTasks(drama.JobTasksOptions{
		Store:     dramastore.New(options.Repository),
		Principal: options.Service.TaskPrincipal,
		Grant:     options.Service.GrantTaskTarget,
		Admission: func() (drama.JobAdmission, error) {
			policy, err := options.Service.Platform().RuntimePolicy()
			if err != nil {
				return drama.JobAdmission{}, err
			}
			return drama.JobAdmission{
				ActiveTaskLimit: policy.Task.ActiveTaskLimit,
				TaskCountLimit:  policy.Resource.TaskCount,
				TaskDataGB:      policy.Resource.TaskDataGB,
			}, nil
		},
		Activity: func(userID, kind string, count int) {
			options.Service.AnalyticsApplication.RecordActivity(userID, kind, count)
		},
		Log:      func(entry *model.TaskLog) error { return options.Repository.Create(entry) },
		Wake:     options.Worker.WakeDispatcher,
		Locker:   options.Service.ResourceStorageLocker,
		Draining: options.Worker.IsDraining,
	})
	if err != nil {
		return nil, err
	}
	media, err := drama.NewMedia(drama.MediaOptions{
		OpenResource: options.Service.OpenResource,
		FFmpegBinary: options.FFmpegBinary,
		ProbeAudio:   options.ProbeAudio,
		UploadTail: func(userID string, resource *model.Resource, file io.ReadSeeker, size int64) (string, error) {
			saved, err := options.Service.UploadResourceFile(userID, "tail.png", size, "image", resource.Width, resource.Height, 0, file, "drama-tail:"+resource.ID)
			if err != nil {
				return "", err
			}
			return saved.ID, nil
		},
	})
	if err != nil {
		return nil, err
	}
	tails, err := drama.NewTailWorker(drama.TailWorkerOptions{
		Coordinator:   options.Coordinator,
		RunTask:       options.Worker.RunTask,
		Draining:      options.Worker.IsDraining,
		WakeScheduler: options.Worker.WakeScheduler,
	})
	if err != nil {
		return nil, err
	}
	canvas := dramaJobCanvas{
		repairResourceDimensions: func(ctx context.Context, resource *model.Resource) {
			if options.Service != nil {
				options.Service.RepairResourceDimensions(ctx, resource)
			}
		},
		repairAssetDocument: func(asset *model.Asset, repair assets.AssetDocumentRepair) (bool, error) {
			if options.Service == nil {
				return false, drama.ErrTaskControlUnavailable
			}
			return options.Service.RepairAssetDocument(asset, repair)
		},
		linkAssetToProject: func(asset *model.Asset, projectID string, now time.Time) error {
			if options.Repository == nil {
				return drama.ErrTaskControlUnavailable
			}
			position, err := options.Repository.NextProjectAssetPosition(projectID, "")
			if err != nil {
				return err
			}
			_, err = options.Repository.LinkProjectAsset(asset, nil, &model.ProjectAssetLink{ID: kernel.NewID(), ProjectID: projectID, AssetID: asset.ID, Position: position, CreatedAt: now})
			return err
		},
		resolveVoiceProfile: options.ResolveVoiceProfile,
	}
	return &dramaJobsHost{ports: drama.JobPorts{Tails: tails, Media: media, Canvas: canvas, Tasks: tasks}}, nil
}

func validateDramaJobsWorker(worker drama.WorkerPort) error {
	if missingDramaJobDependency(worker) {
		return drama.ErrTaskControlUnavailable
	}
	// A nonnil interface can wrap an adapter whose lifecycle was never wired.
	if host, ok := worker.(*dramaWorker); ok {
		if host.worker == nil || host.wake == nil || host.dispatch == nil {
			return drama.ErrTaskControlUnavailable
		}
	}
	return nil
}

func (s *dramaJobsHost) Ports() drama.JobPorts {
	if s == nil {
		return drama.JobPorts{}
	}
	return s.ports
}

// dramaJobCanvas binds the remaining canvas/media owner operations. The
// repository calls stay here; the domain port only sees the results.
type dramaJobCanvas struct {
	repairResourceDimensions func(context.Context, *model.Resource)
	repairAssetDocument      func(*model.Asset, assets.AssetDocumentRepair) (bool, error)
	linkAssetToProject       func(*model.Asset, string, time.Time) error
	resolveVoiceProfile      func(string, string, string, string) (*model.VoiceProfile, error)
}

func (a dramaJobCanvas) RepairResourceDimensions(ctx context.Context, resource *model.Resource) {
	if a.repairResourceDimensions != nil {
		a.repairResourceDimensions(ctx, resource)
	}
}

func (a dramaJobCanvas) RepairAssetDocument(asset *model.Asset, repair assets.AssetDocumentRepair) (bool, error) {
	if a.repairAssetDocument == nil {
		return false, drama.ErrTaskControlUnavailable
	}
	return a.repairAssetDocument(asset, repair)
}

func (a dramaJobCanvas) LinkAssetToProject(asset *model.Asset, projectID string, now time.Time) error {
	if a.linkAssetToProject == nil {
		return drama.ErrTaskControlUnavailable
	}
	return a.linkAssetToProject(asset, projectID, now)
}

func (a dramaJobCanvas) ResolveVoiceProfile(owner, profileID, resourceID, name string) (*model.VoiceProfile, error) {
	if a.resolveVoiceProfile == nil {
		return nil, drama.ErrTaskControlUnavailable
	}
	return a.resolveVoiceProfile(owner, profileID, resourceID, name)
}
