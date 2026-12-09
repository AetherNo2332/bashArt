package app

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"io"
	"mime/multipart"
	"testing"
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/videoprocessing"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/transcode"
)

type step15TestAppearanceStore struct{ *repository.Repository }

func step15TestAppearanceError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &storageTestStorageMappedError{cause: err, target: appearance.ErrRecordNotFound}
	}
	return err
}
func (s step15TestAppearanceStore) SystemSetting(key string) (*model.SystemSetting, error) {
	row, err := s.Repository.SystemSetting(key)
	return row, step15TestAppearanceError(err)
}
func (s step15TestAppearanceStore) Resource(id string) (*model.Resource, error) {
	row, err := s.Repository.Resource(id)
	return row, step15TestAppearanceError(err)
}

type step15TestAppearanceMedia struct{ svc *Service }

func (h step15TestAppearanceMedia) available() bool {
	return h.svc != nil && h.svc.ResourceService != nil
}
func (h step15TestAppearanceMedia) UploadResource(id string, file *multipart.FileHeader, kind string, w, height int, ms int64, keys ...string) (*model.Resource, error) {
	if !h.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return h.svc.ResourceService.UploadResource(id, file, kind, w, height, ms, keys...)
}
func (h step15TestAppearanceMedia) UploadLocalResource(id string, file *multipart.FileHeader, kind string, w, height int, ms int64, keys ...string) (*model.Resource, error) {
	if !h.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return h.svc.ResourceService.UploadLocalResource(id, file, kind, w, height, ms, keys...)
}
func (h step15TestAppearanceMedia) OpenResource(id, key string) (*model.Resource, io.ReadCloser, error) {
	if !h.available() {
		return nil, nil, appearance.ErrRuntimeUnavailable
	}
	return h.svc.ResourceService.OpenResource(id, key)
}
func (h step15TestAppearanceMedia) OpenStoredResourceRange(id string, row *model.Resource, header string) (*assets.ResourceStream, error) {
	if !h.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return h.svc.ResourceService.OpenStoredResourceRange(id, row, header)
}
func (h step15TestAppearanceMedia) PrepareStoredResourceDelivery(id string, row *model.Resource, o assets.AccessOptions, header string) (*assets.ResourceDelivery, error) {
	if !h.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return h.svc.ResourceService.PrepareStoredResourceDelivery(id, row, o, header)
}
func injectStep15AppearanceTestRuntime(t *testing.T, svc *Service) *Service {
	t.Helper()
	if svc == nil || svc.repo == nil {
		t.Fatal("appearance fixture requires repository")
	}
	store := step15TestAppearanceStore{svc.repo}
	if svc.AppearanceRuntime == nil {
		value, err := appearance.New(appearance.Dependencies{Store: store, Media: step15TestAppearanceMedia{svc}, Admin: svc, Locker: svc.ResourceStorageLocker(), DataDir: svc.dataDir})
		if err != nil {
			t.Fatal(err)
		}
		svc.AppearanceRuntime = value
	}
	if svc.DrawingRuntime == nil {
		value, err := appearance.NewDrawing(store, svc)
		if err != nil {
			t.Fatal(err)
		}
		svc.DrawingRuntime = value
	}
	return svc
}

type step15TestProcessingModels struct{ svc *Service }

func (h step15TestProcessingModels) ProcessingModel(channel, key string) (videoprocessing.ProcessingModel, error) {
	item, err := h.svc.repo.ChannelModelByKey(channel, key)
	if err != nil {
		return videoprocessing.ProcessingModel{}, videoprocessing.DeferModelLookupError(err)
	}
	registry := (channelFixtureRegistry{h.svc}).ProtocolRegistry()
	adapter, ok := registry.Resolve(string(item.Protocol))
	if !ok {
		return videoprocessing.ProcessingModel{}, nil
	}
	metadata := adapter.Metadata()
	value := videoprocessing.ProcessingModel{ProtocolID: string(item.Protocol), Name: metadata.Name, Processing: metadata.Kind.IsProcessing()}
	if !value.Processing {
		return value, nil
	}
	if h.svc.ChannelRuntime == nil {
		return value, channeladmin.ErrRuntimeUnavailable
	}
	raw, err := channeladmin.EncodeCatalogModels([]model.ChannelModel{*item})
	if err != nil {
		return value, err
	}
	var snapshots []json.RawMessage
	if err := logicalmodel.DecodeStateJSON(raw, &snapshots); err != nil {
		return value, err
	}
	if len(snapshots) != 1 {
		return value, channeladmin.ErrRuntimeUnavailable
	}
	raw, err = h.svc.ChannelRuntime.NormalizedChannelModelCapabilityRaw(snapshots[0], registry)
	var config *generation.ModelCapabilityConfig
	if err == nil {
		err = logicalmodel.DecodeStateJSON(raw, &config)
	}
	if err == nil && config != nil {
		value.Video = config.Video
	}
	return value, nil
}

type step15TestProbe struct{ svc *Service }

func (h step15TestProbe) ProbeStoredResourceMedia(ctx context.Context, row *model.Resource) (transcode.ProbeResult, error) {
	if h.svc == nil || h.svc.ResourceService == nil {
		return transcode.ProbeResult{}, billing.ErrMediaEstimatorUnavailable
	}
	return h.svc.ResourceService.ProbeStoredResourceMedia(ctx, row)
}
func injectStep15MediaTestRuntime(t *testing.T, svc *Service) *Service {
	t.Helper()
	if svc == nil || svc.repo == nil {
		t.Fatal("media fixture requires repository")
	}
	if svc.ChannelRuntime == nil {
		injectChannelTestRuntime(t, svc)
	}
	if svc.PlaybackRuntime == nil {
		value, err := transcode.NewPlayback(svc.repo, svc.dataDir)
		if err != nil {
			t.Fatal(err)
		}
		svc.PlaybackRuntime = value
	}
	if svc.VideoProcessingRuntime == nil {
		value, err := videoprocessing.New(videoprocessing.Dependencies{Models: step15TestProcessingModels{svc}, Resources: svc.repo, Billing: svc.taskBilling(), Decrypt: svc.DecryptTaskInputJSON})
		if err != nil {
			t.Fatal(err)
		}
		svc.VideoProcessingRuntime = value
	}
	if svc.MediaBillingRuntime == nil {
		value, err := billing.NewMediaEstimator(svc.repo, step15TestProbe{svc})
		if err != nil {
			t.Fatal(err)
		}
		svc.MediaBillingRuntime = value
	}
	return svc
}

// Compatibility projections only: assertions still exercise the real owners.
func (s *Service) appearanceResourceReferences(ids []string) map[string][]adminstorage.AdminResourceReferenceView {
	result := make(map[string][]adminstorage.AdminResourceReferenceView)
	for _, group := range s.AppearanceRuntime.ResourceReferenceGroups(ids) {
		for _, item := range group.References {
			result[group.ResourceID] = append(result[group.ResourceID], adminstorage.AdminResourceReferenceView{Kind: item.Kind, ID: item.ID, Title: item.Title})
		}
	}
	return result
}
func (s *Service) AdminAppearanceResourceReferences(ids []string) []adminstorage.ResourceReferencesGroup {
	refs := s.appearanceResourceReferences(ids)
	result := make([]adminstorage.ResourceReferencesGroup, 0, len(refs))
	for id, items := range refs {
		result = append(result, adminstorage.ResourceReferencesGroup{ResourceID: id, References: items})
	}
	return result
}
func normalizeVideoProcessingOptions(config *generation.VideoProcessingConfig, options map[string]any) (string, error) {
	raw, err := json.Marshal(options)
	if err != nil {
		return "", err
	}
	result, err := videoprocessing.NormalizeOptionsRaw(config, raw)
	if err != nil {
		return "", err
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(result.Options, &values); err != nil {
		return "", err
	}
	for key := range options {
		delete(options, key)
	}
	for key, raw := range values {
		switch key {
		case "fps", "bitrate":
			var value int
			if err := json.Unmarshal(raw, &value); err != nil {
				return "", err
			}
			options[key] = value
		default:
			var value string
			if err := json.Unmarshal(raw, &value); err != nil {
				return "", err
			}
			options[key] = value
		}
	}
	return result.FPSBand, nil
}
func (s *Service) estimateTaskBilling(user string, input map[string]any, capability string) billing.TokenEstimate {
	raw, err := json.Marshal(input)
	if err != nil {
		return billing.TokenEstimate{Err: err}
	}
	return s.MediaBillingRuntime.EstimateTaskBillingRaw(user, raw, capability)
}
