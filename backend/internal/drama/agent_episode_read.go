package drama

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/model"
)

// ReadEpisode authorizes the owning production before reading episode and shots.
// The runtime's existing store stays authoritative; no replacement service/store.
func (s *Runtime) ReadEpisode(userID, projectID, episodeID string) (runops.EpisodeDocument, error) {
	if s == nil || s.repo == nil {
		return runops.EpisodeDocument{}, ErrRuntimeUnavailable
	}
	if _, _, err := s.OwnedDrama(userID, projectID); err != nil {
		return runops.EpisodeDocument{}, err
	}
	episode, err := s.repo.dramaEpisode(projectID, episodeID)
	if err != nil {
		return runops.EpisodeDocument{}, err
	}
	if episode == nil {
		return runops.EpisodeDocument{}, ErrRuntimeUnavailable
	}
	shots, err := s.repo.dramaShots(episode.ID)
	if err != nil {
		return runops.EpisodeDocument{}, err
	}
	raw, err := json.Marshal(struct {
		Episode *model.DramaEpisode `json:"episode"`
		Shots   []model.DramaShot   `json:"shots"`
	}{episode, shots})
	return runops.EpisodeDocument{EpisodeID: episode.ID, Body: raw}, err
}
