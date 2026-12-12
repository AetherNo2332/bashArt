package bootstrap

import (
	"encoding/json"
	"gorm.io/gorm"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *dramaIntegrationStore) ActiveTaskCountForUser(userID string) (int64, error) {
	value0, err := s.repo.ActiveTaskCountForUser(userID)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) AddDramaEpisodeSource(projectID string, chapter *model.ProjectUnit, episode *model.DramaEpisode, placement *drama.DramaEpisodePlacement) error {
	var converted *repository.DramaEpisodePlacement
	if placement != nil {
		converted = &repository.DramaEpisodePlacement{AnchorEpisodeID: placement.AnchorEpisodeID, Before: placement.Before}
	}
	return dramaIntegrationStoreError(s.repo.AddDramaEpisodeSource(projectID, chapter, episode, converted))
}

func (s *dramaIntegrationStore) AdoptDramaSegmentVideo(segment model.DramaSegment, fields json.RawMessage, cascade bool) (bool, int64, error) {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return false, 0, err
	}
	value0, value1, err := s.repo.AdoptDramaSegmentVideo(segment, patch, cascade)
	return value0, value1, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) AppendDramaEpisodes(production *model.DramaProduction, episodes []model.DramaEpisode, expectedCursor int) error {
	return dramaIntegrationStoreError(s.repo.AppendDramaEpisodes(production, episodes, expectedCursor))
}

func (s *dramaIntegrationStore) ApplyDramaScript(episodeID string, revision *int64, fields json.RawMessage, shots []model.DramaShot) (bool, error) {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.ApplyDramaScript(episodeID, revision, patch, shots)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) AssetsForUserIDs(userID string, ids []string) ([]model.Asset, error) {
	value0, err := s.repo.AssetsForUserIDs(userID, ids)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) BillingOrder(id string) (*model.BillingOrder, error) {
	value0, err := s.repo.BillingOrder(id)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) CancelQueuedDramaJobs(projectID string, filter drama.JobFilter) error {
	return dramaIntegrationStoreError(s.repo.CancelQueuedDramaJobs(projectID, func(db *gorm.DB) *gorm.DB {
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

func (s *dramaIntegrationStore) CreateDramaCasts(casts []model.DramaCast) error {
	return dramaIntegrationStoreError(s.repo.CreateDramaCasts(casts))
}

func (s *dramaIntegrationStore) CreateDramaJobs(jobs []model.DramaJob) error {
	return dramaIntegrationStoreError(s.repo.CreateDramaJobs(jobs))
}

func (s *dramaIntegrationStore) CreateDramaProject(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes ...model.DramaEpisode) error {
	return dramaIntegrationStoreError(s.repo.CreateDramaProject(project, chapters, production, episodes...))
}

func (s *dramaIntegrationStore) CreateDramaTake(take *model.DramaTake) error {
	return dramaIntegrationStoreError(s.repo.CreateDramaTake(take))
}

func (s *dramaIntegrationStore) DeleteDramaCastLook(projectID, lookID string) error {
	return dramaIntegrationStoreError(s.repo.DeleteDramaCastLook(projectID, lookID))
}

func (s *dramaIntegrationStore) DeleteDramaEpisode(projectID, episodeID string, releaseChapterIDs []string, confirmed bool) error {
	return dramaIntegrationStoreError(s.repo.DeleteDramaEpisode(projectID, episodeID, releaseChapterIDs, confirmed))
}

func (s *dramaIntegrationStore) DeleteDramaProductionData(projectID string) error {
	return dramaIntegrationStoreError(s.repo.DeleteDramaProductionData(projectID))
}

func (s *dramaIntegrationStore) DeleteDramaShot(shot model.DramaShot) error {
	return dramaIntegrationStoreError(s.repo.DeleteDramaShot(shot))
}

func (s *dramaIntegrationStore) DramaBillingTotals(userID string, projectIDs []string) (map[string]drama.DramaBillingTotals, error) {
	value0, err := s.repo.DramaBillingTotals(userID, projectIDs)
	converted := make(map[string]drama.DramaBillingTotals, len(value0))
	for key, value := range value0 {
		converted[key] = drama.DramaBillingTotals(value)
	}
	return converted, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) DramaCast(projectID string, id string) (*model.DramaCast, error) {
	value0, err := s.repo.DramaCast(projectID, id)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) DramaCasts(projectID string) ([]model.DramaCast, error) {
	value0, err := s.repo.DramaCasts(projectID)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) DramaChapterOutline(projectID string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChapterOutline(projectID)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) DramaChapterSummaries(projectID string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChapterSummaries(projectID)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) DramaChapters(projectID string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChapters(projectID)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) DramaChaptersByIDs(projectID string, ids []string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChaptersByIDs(projectID, ids)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) DramaCoverResources(projectIDs []string, limit int) (map[string][]string, error) {
	value0, err := s.repo.DramaCoverResources(projectIDs, limit)
	return value0, dramaIntegrationStoreError(err)
}
