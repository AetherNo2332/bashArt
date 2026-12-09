package main

import (
	"encoding/json"
	"yingce/backend/internal/service"
)

func (h *step15HTTP) ListDramasRaw(userID string, req service.DramaListRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.ListDramas(userID, req))
}

func (h *step15HTTP) DramaAssetSchemesRaw() (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaAssetSchemes(), nil)
}

func (h *step15HTTP) DramaModelCatalogRaw(userID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaModelCatalog(userID))
}

func (h *step15HTTP) EstimateDramaRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaEstimateRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.EstimateDrama(userID, req))
}

func (h *step15HTTP) CreateDramaRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateDramaRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.CreateDrama(userID, req))
}

func (h *step15HTTP) DramaDraftRaw(userID string, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaDraft(userID, projectID))
}

func (h *step15HTTP) SaveDramaDraftRaw(userID string, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateDramaRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.SaveDramaDraft(userID, projectID, req))
}

func (h *step15HTTP) DramaSummaryRaw(userID string, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaSummary(userID, projectID))
}

func (h *step15HTTP) UpdateDramaSettingsRaw(userID string, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaSettingsRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.UpdateDramaSettings(userID, projectID, req))
}

func (h *step15HTTP) SetDramaRunningRaw(userID string, projectID string, running bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.SetDramaRunning(userID, projectID, running))
}

func (h *step15HTTP) RetryFailedDramaRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.RetryFailedDrama(userID, projectID))
}

func (h *step15HTTP) DramaJobsRaw(userID string, projectID string, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaJobs(userID, projectID, limit))
}

func (h *step15HTTP) ReleaseDramaMediaRaw(userID string, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ReleaseDramaMediaRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.ReleaseDramaMedia(userID, projectID, req))
}

func (h *step15HTTP) DramaJobDetailRaw(userID string, projectID string, jobID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaJobDetail(userID, projectID, jobID))
}

func (h *step15HTTP) RegenerateDramaCastsRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.RegenerateDramaCastsRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.RegenerateDramaCasts(userID, projectID, req))
}

func (h *step15HTTP) DramaChapterOutlineRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaChapterOutline(userID, projectID))
}

func (h *step15HTTP) ProduceDramaChaptersRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ProduceDramaChaptersRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.ProduceDramaChapters(userID, projectID, req))
}

func (h *step15HTTP) DramaChapterRaw(userID string, projectID string, chapterID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaChapter(userID, projectID, chapterID))
}

func (h *step15HTTP) UpdateDramaChapterRaw(userID, projectID, chapterID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaChapterRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.UpdateDramaChapter(userID, projectID, chapterID, req))
}

func (h *step15HTTP) AddDramaEpisodeRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.AddDramaEpisodeRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.AddDramaEpisode(userID, projectID, req))
}

func (h *step15HTTP) DramaEpisodeDetailRaw(userID string, projectID string, episodeID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaEpisodeDetail(userID, projectID, episodeID))
}

func (h *step15HTTP) UpdateDramaEpisodeRaw(userID, projectID, episodeID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaEpisodeRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.UpdateDramaEpisode(userID, projectID, episodeID, req))
}

func (h *step15HTTP) ApproveDramaEpisodeRaw(userID, projectID, episodeID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.ApproveDramaEpisode(userID, projectID, episodeID))
}

func (h *step15HTTP) RescriptDramaEpisodeRaw(userID string, projectID string, episodeID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.RescriptDramaEpisode(userID, projectID, episodeID))
}

func (h *step15HTTP) GenerateDramaSegmentsRaw(userID, projectID, episodeID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.GenerateDramaSegmentsRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.GenerateDramaSegments(userID, projectID, episodeID, req))
}

func (h *step15HTTP) RequestDramaSegmentPromptsRaw(userID string, projectID string, episodeID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.GenerateDramaSegmentsRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.RequestDramaSegmentPrompts(userID, projectID, episodeID, req))
}

func (h *step15HTTP) ReprocessDramaSegmentVideoRaw(userID, projectID, episodeID string, index int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.ReprocessDramaSegmentVideo(userID, projectID, episodeID, index))
}

func (h *step15HTTP) UpdateDramaSegmentRaw(userID string, projectID string, episodeID string, index int, raw json.RawMessage) error {
	if err := h.Ready(); err != nil {
		return err
	}
	var req service.UpdateDramaSegmentRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return err
	}
	return h.Service.DramaApplication.UpdateDramaSegment(userID, projectID, episodeID, index, req)
}

func (h *step15HTTP) AdoptDramaSegmentVideoRaw(userID, projectID, episodeID string, index int, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.AdoptDramaSegmentVideoRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.AdoptDramaSegmentVideo(userID, projectID, episodeID, index, req))
}

func (h *step15HTTP) DramaCanvasRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaCanvas(userID, projectID))
}

func (h *step15HTTP) DramaCanvasAssetsRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaCanvasAssetsRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaCanvasAssets(userID, projectID, req))
}

func (h *step15HTTP) DramaTakesRaw(userID, projectID, ownerID, kind string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaTakes(userID, projectID, ownerID, kind))
}

func (h *step15HTTP) UpdateDramaShotRaw(userID, projectID, shotID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaShotRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.UpdateDramaShot(userID, projectID, shotID, req))
}

func (h *step15HTTP) InsertDramaShotRaw(userID, projectID, shotID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.InsertDramaShotRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.InsertDramaShot(userID, projectID, shotID, req))
}

func (h *step15HTTP) DramaCastsRaw(userID string, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaCasts(userID, projectID))
}

func (h *step15HTTP) UpdateDramaCastRaw(userID string, projectID string, castID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaCastRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.UpdateDramaCast(userID, projectID, castID, req))
}

func (h *step15HTTP) SetDramaCastImageRaw(userID, projectID, castID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.SetDramaCastImageRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.SetDramaCastImage(userID, projectID, castID, req))
}

func (h *step15HTTP) AddDramaCastLookRaw(userID, projectID, castID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaCastLookRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.AddDramaCastLook(userID, projectID, castID, req))
}

func (h *step15HTTP) UpdateDramaCastLookRaw(userID, projectID, lookID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaCastLookRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.UpdateDramaCastLook(userID, projectID, lookID, req))
}

func (h *step15HTTP) DeleteDramaCastLookRaw(userID, projectID, lookID string, restyleSegments bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DeleteDramaCastLook(userID, projectID, lookID, restyleSegments))
}

func (h *step15HTTP) SetDramaCastVoiceRaw(userID, projectID, castID string, raw json.RawMessage, clear bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.SetDramaCastVoiceRequest
	if err := step15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.SetDramaCastVoice(userID, projectID, castID, req, clear))
}

func (h *step15HTTP) DramaCastImpactRaw(userID string, projectID string, castID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.DramaCastImpact(userID, projectID, castID))
}

func (h *step15HTTP) RegenerateDramaCastRaw(userID string, projectID string, castID string, restyleSegments bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.DramaApplication.RegenerateDramaCast(userID, projectID, castID, restyleSegments))
}
