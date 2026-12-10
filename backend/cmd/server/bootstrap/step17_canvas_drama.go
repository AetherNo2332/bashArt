package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17CanvasDramaReader struct {
	repo   *repository.Repository
	domain *drama.Runtime
}

var _ runops.DramaEpisodeReader = step17CanvasDramaReader{}

func (h step17CanvasDramaReader) ReadEpisode(userID, projectID, episodeID string) (runops.EpisodeDocument, error) {
	if h.repo == nil || h.domain == nil {
		return runops.EpisodeDocument{}, runops.ErrUnavailable
	}
	if _, _, err := h.domain.OwnedDrama(userID, projectID); err != nil {
		return runops.EpisodeDocument{}, err
	}
	episode, err := h.repo.DramaEpisode(projectID, episodeID)
	if err != nil {
		return runops.EpisodeDocument{}, err
	}
	if episode == nil {
		return runops.EpisodeDocument{}, runops.ErrUnavailable
	}
	shots, err := h.repo.DramaShots(episode.ID)
	if err != nil {
		return runops.EpisodeDocument{}, err
	}
	raw, err := json.Marshal(struct {
		Episode *model.DramaEpisode `json:"episode"`
		Shots   []model.DramaShot   `json:"shots"`
	}{episode, shots})
	return runops.EpisodeDocument{EpisodeID: episode.ID, Body: raw}, err
}
