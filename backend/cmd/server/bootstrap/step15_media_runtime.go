package bootstrap

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/videoprocessing"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/transcode"
)

type step15ProcessingModels struct {
	repo *repository.Repository
	// prepare assigns ModelRuntime after newStep15MediaRuntime, so resolve it
	// per lookup instead of capturing nil at construction.
	registry     protocol.ProtocolRegistryPort
	modelRuntime func() *logicalmodel.Runtime
}

var _ videoprocessing.ModelLookup = step15ProcessingModels{}

func (h step15ProcessingModels) ProcessingModel(channelID, key string) (videoprocessing.ProcessingModel, error) {
	if h.repo == nil || h.registry == nil {
		return videoprocessing.ProcessingModel{}, videoprocessing.ErrRuntimeUnavailable
	}
	item, err := h.repo.ChannelModelByKey(channelID, key)
	if err != nil {
		return videoprocessing.ProcessingModel{}, videoprocessing.DeferModelLookupError(err)
	}
	if item == nil {
		return videoprocessing.ProcessingModel{}, videoprocessing.ErrRuntimeUnavailable
	}
	registry := h.registry.ProtocolRegistry()
	if registry == nil {
		return videoprocessing.ProcessingModel{}, videoprocessing.ErrRuntimeUnavailable
	}
	adapter, ok := registry.Resolve(string(item.Protocol))
	if !ok {
		return videoprocessing.ProcessingModel{}, nil
	}
	metadata := adapter.Metadata()
	selected := videoprocessing.ProcessingModel{ProtocolID: string(item.Protocol), Name: metadata.Name, Processing: metadata.Kind.IsProcessing()}
	if !selected.Processing {
		return selected, nil
	}
	// CapabilityConfigJSON is json:"-" on the persistence record. Pass the
	// model owner's explicit state wire so normalization sees the stored config.
	raw, err := json.Marshal(struct {
		model.ChannelModel
		RuntimeState logicalmodel.StateChannelWire `json:"runtimeState"`
	}{*item, logicalmodel.StateChannelWire{Record: *item, CapabilityJSON: item.CapabilityConfigJSON}})
	if err != nil {
		return videoprocessing.ProcessingModel{}, err
	}
	if h.modelRuntime == nil {
		return selected, videoprocessing.ErrRuntimeUnavailable
	}
	modelRuntime := h.modelRuntime()
	if modelRuntime == nil {
		return selected, videoprocessing.ErrRuntimeUnavailable
	}
	normalized, err := modelRuntime.NormalizedChannelModelCapabilityRaw(raw)
	// A processing model with invalid/missing configuration remains identified;
	// admission reports its existing actionable configuration error.
	if err != nil {
		return selected, nil
	}
	var config generation.ModelCapabilityConfig
	if err := json.Unmarshal(normalized, &config); err != nil {
		return selected, nil
	}
	selected.Video = config.Video
	return selected, nil
}

type step15MediaProbe struct {
	// prepare assigns ResourceService after newStep15MediaRuntime, so resolve
	// it per probe instead of capturing nil at construction.
	resources func() *resource.Service
}

func (h step15MediaProbe) ProbeStoredResourceMedia(ctx context.Context, row *model.Resource) (transcode.ProbeResult, error) {
	if h.resources == nil {
		return transcode.ProbeResult{}, billing.ErrMediaEstimatorUnavailable
	}
	resources := h.resources()
	if resources == nil {
		return transcode.ProbeResult{}, billing.ErrMediaEstimatorUnavailable
	}
	return resources.ProbeStoredResourceMedia(ctx, row)
}

func newStep15MediaRuntime(repo *repository.Repository, svc *Host, dataDir string) (*transcode.PlaybackService, *videoprocessing.Service, *billing.MediaEstimator, error) {
	if repo == nil || svc == nil {
		return nil, nil, nil, videoprocessing.ErrRuntimeUnavailable
	}
	playback, err := transcode.NewPlayback(repo, dataDir)
	if err != nil {
		return nil, nil, nil, err
	}
	processing, err := videoprocessing.New(videoprocessing.Dependencies{Models: step15ProcessingModels{repo: repo, registry: svc.PluginApplication, modelRuntime: func() *logicalmodel.Runtime { return svc.ModelRuntime }}, Resources: repo, Billing: svc.TaskBillingRuntime(), Decrypt: svc.DecryptTaskInputJSON})
	if err != nil {
		return nil, nil, nil, err
	}
	estimate, err := billing.NewMediaEstimator(repo, step15MediaProbe{resources: func() *resource.Service { return svc.ResourceService }})
	if err != nil {
		return nil, nil, nil, err
	}
	return playback, processing, estimate, nil
}
