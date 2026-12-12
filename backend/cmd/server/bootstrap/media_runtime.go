package bootstrap

import (
	"yingce/backend/internal/billing"
	"yingce/backend/internal/provider/videoprocessing"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/transcode"
)

// newMediaRuntime keeps playback, processing and media billing construction in
// the composition root. Both late-bound ports resolve their owner per call
// because prepare assigns ModelRuntime and ResourceService after this point.
func newMediaRuntime(repo *repository.Repository, svc *Host, dataDir string) (*transcode.PlaybackService, *videoprocessing.Service, *billing.MediaEstimator, error) {
	if repo == nil || svc == nil {
		return nil, nil, nil, videoprocessing.ErrRuntimeUnavailable
	}
	playback, err := transcode.NewPlayback(repo, dataDir)
	if err != nil {
		return nil, nil, nil, err
	}
	models := videoprocessing.NewChannelModelLookup(videoprocessing.ChannelModelLookupOptions{
		Store:    repo,
		Registry: svc.PluginApplication,
		Normalizer: func() videoprocessing.CapabilityNormalizer {
			if svc.ModelRuntime == nil {
				return nil
			}
			return svc.ModelRuntime
		},
	})
	processing, err := videoprocessing.New(videoprocessing.Dependencies{Models: models, Resources: repo, Billing: svc.TaskBillingRuntime(), Decrypt: svc.DecryptTaskInputJSON})
	if err != nil {
		return nil, nil, nil, err
	}
	estimate, err := billing.NewMediaEstimator(repo, billing.NewLateMediaProbe(func() billing.MediaProbe {
		if svc.ResourceService == nil {
			return nil
		}
		return svc.ResourceService
	}))
	if err != nil {
		return nil, nil, nil, err
	}
	return playback, processing, estimate, nil
}
