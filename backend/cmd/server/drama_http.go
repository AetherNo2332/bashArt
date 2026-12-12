package main

import (
	"encoding/json"
	"yingce/backend/internal/service"
)

func (h *contentHTTP) ListDramasRaw(userID string, req service.DramaListRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.ListDramas(userID, req))
}

func (h *contentHTTP) DramaAssetSchemesRaw() (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaAssetSchemes(), nil)
}

func (h *contentHTTP) DramaModelCatalogRaw(userID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaModelCatalog(userID))
}

func (h *contentHTTP) EstimateDramaRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaEstimateRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.EstimateDrama(userID, req))
}

func (h *contentHTTP) CreateDramaRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateDramaRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.CreateDrama(userID, req))
}

func (h *contentHTTP) DramaDraftRaw(userID string, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaDraft(userID, projectID))
}

func (h *contentHTTP) SaveDramaDraftRaw(userID string, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateDramaRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.SaveDramaDraft(userID, projectID, req))
}

func (h *contentHTTP) DramaSummaryRaw(userID string, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaSummary(userID, projectID))
}

func (h *contentHTTP) UpdateDramaSettingsRaw(userID string, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaSettingsRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.UpdateDramaSettings(userID, projectID, req))
}

func (h *contentHTTP) SetDramaRunningRaw(userID string, projectID string, running bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.SetDramaRunning(userID, projectID, running))
}

func (h *contentHTTP) RetryFailedDramaRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.RetryFailedDrama(userID, projectID))
}

func (h *contentHTTP) DramaJobsRaw(userID string, projectID string, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaJobs(userID, projectID, limit))
}

func (h *contentHTTP) ReleaseDramaMediaRaw(userID string, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ReleaseDramaMediaRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.ReleaseDramaMedia(userID, projectID, req))
}

func (h *contentHTTP) DramaJobDetailRaw(userID string, projectID string, jobID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaJobDetail(userID, projectID, jobID))
}

func (h *contentHTTP) RegenerateDramaCastsRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.RegenerateDramaCastsRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.RegenerateDramaCasts(userID, projectID, req))
}

func (h *contentHTTP) DramaChapterOutlineRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaChapterOutline(userID, projectID))
}

func (h *contentHTTP) ProduceDramaChaptersRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ProduceDramaChaptersRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.ProduceDramaChapters(userID, projectID, req))
}

func (h *contentHTTP) DramaChapterRaw(userID string, projectID string, chapterID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaChapter(userID, projectID, chapterID))
}

func (h *contentHTTP) UpdateDramaChapterRaw(userID, projectID, chapterID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaChapterRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.UpdateDramaChapter(userID, projectID, chapterID, req))
}

func (h *contentHTTP) AddDramaEpisodeRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.AddDramaEpisodeRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.AddDramaEpisode(userID, projectID, req))
}

func (h *contentHTTP) DramaEpisodeDetailRaw(userID string, projectID string, episodeID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaEpisodeDetail(userID, projectID, episodeID))
}

func (h *contentHTTP) UpdateDramaEpisodeRaw(userID, projectID, episodeID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaEpisodeRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.UpdateDramaEpisode(userID, projectID, episodeID, req))
}

func (h *contentHTTP) ApproveDramaEpisodeRaw(userID, projectID, episodeID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.ApproveDramaEpisode(userID, projectID, episodeID))
}

func (h *contentHTTP) RescriptDramaEpisodeRaw(userID string, projectID string, episodeID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.RescriptDramaEpisode(userID, projectID, episodeID))
}

func (h *contentHTTP) GenerateDramaSegmentsRaw(userID, projectID, episodeID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.GenerateDramaSegmentsRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.GenerateDramaSegments(userID, projectID, episodeID, req))
}

func (h *contentHTTP) RequestDramaSegmentPromptsRaw(userID string, projectID string, episodeID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.GenerateDramaSegmentsRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.RequestDramaSegmentPrompts(userID, projectID, episodeID, req))
}

func (h *contentHTTP) ReprocessDramaSegmentVideoRaw(userID, projectID, episodeID string, index int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.ReprocessDramaSegmentVideo(userID, projectID, episodeID, index))
}

func (h *contentHTTP) UpdateDramaSegmentRaw(userID string, projectID string, episodeID string, index int, raw json.RawMessage) error {
	if err := h.Ready(); err != nil {
		return err
	}
	var req service.UpdateDramaSegmentRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return err
	}
	return h.Host.DramaApplication.UpdateDramaSegment(userID, projectID, episodeID, index, req)
}

func (h *contentHTTP) AdoptDramaSegmentVideoRaw(userID, projectID, episodeID string, index int, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.AdoptDramaSegmentVideoRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.AdoptDramaSegmentVideo(userID, projectID, episodeID, index, req))
}

func (h *contentHTTP) DramaCanvasRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaCanvas(userID, projectID))
}

func (h *contentHTTP) DramaCanvasAssetsRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaCanvasAssetsRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaCanvasAssets(userID, projectID, req))
}

func (h *contentHTTP) DramaTakesRaw(userID, projectID, ownerID, kind string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaTakes(userID, projectID, ownerID, kind))
}

func (h *contentHTTP) UpdateDramaShotRaw(userID, projectID, shotID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaShotRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.UpdateDramaShot(userID, projectID, shotID, req))
}

func (h *contentHTTP) InsertDramaShotRaw(userID, projectID, shotID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.InsertDramaShotRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.InsertDramaShot(userID, projectID, shotID, req))
}

func (h *contentHTTP) DramaCastsRaw(userID string, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaCasts(userID, projectID))
}

func (h *contentHTTP) UpdateDramaCastRaw(userID string, projectID string, castID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaCastRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.UpdateDramaCast(userID, projectID, castID, req))
}

func (h *contentHTTP) SetDramaCastImageRaw(userID, projectID, castID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.SetDramaCastImageRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.SetDramaCastImage(userID, projectID, castID, req))
}

func (h *contentHTTP) AddDramaCastLookRaw(userID, projectID, castID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaCastLookRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.AddDramaCastLook(userID, projectID, castID, req))
}

func (h *contentHTTP) UpdateDramaCastLookRaw(userID, projectID, lookID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaCastLookRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.UpdateDramaCastLook(userID, projectID, lookID, req))
}

func (h *contentHTTP) DeleteDramaCastLookRaw(userID, projectID, lookID string, restyleSegments bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DeleteDramaCastLook(userID, projectID, lookID, restyleSegments))
}

func (h *contentHTTP) SetDramaCastVoiceRaw(userID, projectID, castID string, raw json.RawMessage, clear bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.SetDramaCastVoiceRequest
	if err := decodeContentHTTPJSON(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.SetDramaCastVoice(userID, projectID, castID, req, clear))
}

func (h *contentHTTP) DramaCastImpactRaw(userID string, projectID string, castID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.DramaCastImpact(userID, projectID, castID))
}

func (h *contentHTTP) RegenerateDramaCastRaw(userID string, projectID string, castID string, restyleSegments bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.DramaApplication.RegenerateDramaCast(userID, projectID, castID, restyleSegments))
}
