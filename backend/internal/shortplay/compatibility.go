package shortplay

import (
	"encoding/json"
	"errors"
	"net/http"

	"yingce/backend/internal/kernel"
)

// HTTPError preserves the established transport classification at a consumer boundary.
func HTTPError(err error) error {
	if err == nil {
		return nil
	}
	var conflict *ConflictError
	if errors.As(err, &conflict) {
		return kernel.WrapAppError(http.StatusConflict, conflict.Message, err)
	}
	var missing *NotFoundError
	if errors.As(err, &missing) {
		return kernel.WrapAppError(http.StatusNotFound, missing.Message, err)
	}
	var invalid *ValidationError
	if errors.As(err, &invalid) {
		return kernel.WrapAppError(http.StatusBadRequest, invalid.Message, err)
	}
	if errors.Is(err, ErrNameTaken) {
		result := kernel.WrapAppError(http.StatusConflict, "已有同名作品，请换一个名称", err)
		result.Reason = kernel.ReasonProjectNameConflict
		return result
	}
	if errors.Is(err, ErrNotFound) {
		return kernel.WrapAppError(http.StatusNotFound, "短剧不存在", err)
	}
	return err
}

func (s *Service) available() error {
	if s == nil || nilDependency(s.store) {
		return errors.New("shortplay: service is not configured")
	}
	return nil
}

func (s *Service) ShortplayAssets(userID, ref string) ([]AssetSummary, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	result, err := s.ListAssets(userID, ref)
	return result, HTTPError(err)
}
func (s *Service) UpsertShortplayAsset(userID, ref string, req UpsertAssetRequest) (AssetSummary, error) {
	if err := s.available(); err != nil {
		return AssetSummary{}, err
	}
	result, err := s.UpsertAsset(userID, ref, req)
	return result, HTTPError(err)
}
func (s *Service) EnsureShortplayEpisodeCanvas(userID, ref, episode string) (EnsureCanvasResult, error) {
	if err := s.available(); err != nil {
		return EnsureCanvasResult{}, err
	}
	result, err := s.EnsureEpisodeCanvas(userID, ref, episode)
	return result, HTTPError(err)
}
func (s *Service) ShortplayByCanvas(userID, canvasID string) (CanvasBinding, bool, error) {
	if err := s.available(); err != nil {
		return CanvasBinding{}, false, err
	}
	result, found, err := s.ByCanvas(userID, canvasID)
	return result, found, HTTPError(err)
}
func (s *Service) QueueShortplayExtract(userID, ref string) (ExtractQueueResult, error) {
	if err := s.available(); err != nil {
		return ExtractQueueResult{}, err
	}
	result, err := s.QueueExtract(userID, ref)
	return result, HTTPError(err)
}
func (s *Service) QueueShortplayAssetImages(userID, ref string, req QueueAssetImagesRequest) (ImageQueueResult, error) {
	if err := s.available(); err != nil {
		return ImageQueueResult{}, err
	}
	result, err := s.QueueAssetImages(userID, ref, req)
	return result, HTTPError(err)
}
func (s *Service) QueueShortplayAssetAudio(userID, ref string, req QueueAssetAudioRequest) (AudioQueueResult, error) {
	if err := s.available(); err != nil {
		return AudioQueueResult{}, err
	}
	result, err := s.QueueAssetAudio(userID, ref, req)
	return result, HTTPError(err)
}
func (s *Service) PlaceShortplayAssetCards(userID, ref, episode string, req PlaceAssetRequest) (PlaceAssetResult, error) {
	if err := s.available(); err != nil {
		return PlaceAssetResult{}, err
	}
	result, err := s.PlaceAssetCards(userID, ref, episode, req)
	return result, HTTPError(err)
}
func (s *Service) AdoptShortplayAsset(userID, ref string, req AdoptAssetRequest) (AdoptAssetResult, error) {
	if err := s.available(); err != nil {
		return AdoptAssetResult{}, err
	}
	result, err := s.AdoptAsset(userID, ref, req)
	return result, HTTPError(err)
}
func (s *Service) ApplyShortplayAssetImageFromCanvas(userID, canvasID string, assetID int, resourceID string) (AssetSummary, bool, error) {
	if err := s.available(); err != nil {
		return AssetSummary{}, false, err
	}
	result, applied, err := s.ApplyAssetImageFromCanvas(userID, canvasID, assetID, resourceID)
	return result, applied, HTTPError(err)
}
func (s *Service) UpdateShortplaySettings(userID, projectID string, raw json.RawMessage) (SettingsUpdateResult, error) {
	if err := s.available(); err != nil {
		return SettingsUpdateResult{}, err
	}
	result, err := s.UpdateSettings(userID, projectID, raw)
	return result, HTTPError(err)
}
