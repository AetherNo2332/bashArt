package bootstrap

import (
	"encoding/json"
	"gorm.io/gorm"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *dramaStore) ActiveTaskCountForUser(userID string) (int64, error) {
	value0, err := s.repo.ActiveTaskCountForUser(userID)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) AddDramaEpisodeSource(projectID string, chapter *model.ProjectUnit, episode *model.DramaEpisode, placement *drama.DramaEpisodePlacement) error {
	var converted *repository.DramaEpisodePlacement
	if placement != nil {
		converted = &repository.DramaEpisodePlacement{AnchorEpisodeID: placement.AnchorEpisodeID, Before: placement.Before}
	}
	return dramaStoreError(s.repo.AddDramaEpisodeSource(projectID, chapter, episode, converted))
}

func (s *dramaStore) AdoptDramaSegmentVideo(segment model.DramaSegment, fields json.RawMessage, cascade bool) (bool, int64, error) {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return false, 0, err
	}
	value0, value1, err := s.repo.AdoptDramaSegmentVideo(segment, patch, cascade)
	return value0, value1, dramaStoreError(err)
}

func (s *dramaStore) AppendDramaEpisodes(production *model.DramaProduction, episodes []model.DramaEpisode, expectedCursor int) error {
	return dramaStoreError(s.repo.AppendDramaEpisodes(production, episodes, expectedCursor))
}

func (s *dramaStore) ApplyDramaScript(episodeID string, revision *int64, fields json.RawMessage, shots []model.DramaShot) (bool, error) {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.ApplyDramaScript(episodeID, revision, patch, shots)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) AssetsForUserIDs(userID string, ids []string) ([]model.Asset, error) {
	value0, err := s.repo.AssetsForUserIDs(userID, ids)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) BillingOrder(id string) (*model.BillingOrder, error) {
	value0, err := s.repo.BillingOrder(id)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) CancelQueuedDramaJobs(projectID string, filter drama.JobFilter) error {
	return dramaStoreError(s.repo.CancelQueuedDramaJobs(projectID, func(db *gorm.DB) *gorm.DB {
		if filter.EpisodeID != "" {
			db = db.Where("episode_id = ?", filter.EpisodeID)
		}
		if filter.CastID != "" {
			db = db.Where("cast_id = ?", filter.CastID)
		}
		if filter.Kind != "" {
			db = db.Where("kind = ?", filter.Kind)
		}
		return db
	}))
}

func (s *dramaStore) CreateDramaCasts(casts []model.DramaCast) error {
	return dramaStoreError(s.repo.CreateDramaCasts(casts))
}

func (s *dramaStore) CreateDramaJobs(jobs []model.DramaJob) error {
	return dramaStoreError(s.repo.CreateDramaJobs(jobs))
}

func (s *dramaStore) CreateDramaProject(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes ...model.DramaEpisode) error {
	return dramaStoreError(s.repo.CreateDramaProject(project, chapters, production, episodes...))
}

func (s *dramaStore) CreateDramaTake(take *model.DramaTake) error {
	return dramaStoreError(s.repo.CreateDramaTake(take))
}

func (s *dramaStore) DeleteDramaCastLook(projectID, lookID string) error {
	return dramaStoreError(s.repo.DeleteDramaCastLook(projectID, lookID))
}

func (s *dramaStore) DeleteDramaEpisode(projectID, episodeID string, releaseChapterIDs []string, confirmed bool) error {
	return dramaStoreError(s.repo.DeleteDramaEpisode(projectID, episodeID, releaseChapterIDs, confirmed))
}

func (s *dramaStore) DeleteDramaProductionData(projectID string) error {
	return dramaStoreError(s.repo.DeleteDramaProductionData(projectID))
}

func (s *dramaStore) DeleteDramaShot(shot model.DramaShot) error {
	return dramaStoreError(s.repo.DeleteDramaShot(shot))
}

func (s *dramaStore) DramaBillingTotals(userID string, projectIDs []string) (map[string]drama.DramaBillingTotals, error) {
	value0, err := s.repo.DramaBillingTotals(userID, projectIDs)
	converted := make(map[string]drama.DramaBillingTotals, len(value0))
	for key, value := range value0 {
		converted[key] = drama.DramaBillingTotals(value)
	}
	return converted, dramaStoreError(err)
}

func (s *dramaStore) DramaCast(projectID string, id string) (*model.DramaCast, error) {
	value0, err := s.repo.DramaCast(projectID, id)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) DramaCasts(projectID string) ([]model.DramaCast, error) {
	value0, err := s.repo.DramaCasts(projectID)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) DramaChapterOutline(projectID string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChapterOutline(projectID)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) DramaChapterSummaries(projectID string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChapterSummaries(projectID)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) DramaChapters(projectID string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChapters(projectID)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) DramaChaptersByIDs(projectID string, ids []string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChaptersByIDs(projectID, ids)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) DramaCoverResources(projectIDs []string, limit int) (map[string][]string, error) {
	value0, err := s.repo.DramaCoverResources(projectIDs, limit)
	return value0, dramaStoreError(err)
}
