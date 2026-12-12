package drama

import (
	"encoding/json"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *runtimeFixtureStore) ActiveTaskCountForUser(userID string) (int64, error) {
	value0, err := s.repo.ActiveTaskCountForUser(userID)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) AddDramaEpisodeSource(projectID string, chapter *model.ProjectUnit, episode *model.DramaEpisode, placement *DramaEpisodePlacement) error {
	var converted *repository.DramaEpisodePlacement
	if placement != nil {
		converted = &repository.DramaEpisodePlacement{AnchorEpisodeID: placement.AnchorEpisodeID, Before: placement.Before}
	}
	return runtimeFixtureStoreError(s.repo.AddDramaEpisodeSource(projectID, chapter, episode, converted))
}

func (s *runtimeFixtureStore) AdoptDramaSegmentVideo(segment model.DramaSegment, fields json.RawMessage, cascade bool) (bool, int64, error) {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return false, 0, err
	}
	value0, value1, err := s.repo.AdoptDramaSegmentVideo(segment, patch, cascade)
	return value0, value1, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) AppendDramaEpisodes(production *model.DramaProduction, episodes []model.DramaEpisode, expectedCursor int) error {
	return runtimeFixtureStoreError(s.repo.AppendDramaEpisodes(production, episodes, expectedCursor))
}

func (s *runtimeFixtureStore) ApplyDramaScript(episodeID string, revision *int64, fields json.RawMessage, shots []model.DramaShot) (bool, error) {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.ApplyDramaScript(episodeID, revision, patch, shots)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) AssetsForUserIDs(userID string, ids []string) ([]model.Asset, error) {
	value0, err := s.repo.AssetsForUserIDs(userID, ids)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) BillingOrder(id string) (*model.BillingOrder, error) {
	value0, err := s.repo.BillingOrder(id)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) CancelQueuedDramaJobs(projectID string, filter JobFilter) error {
	return runtimeFixtureStoreError(s.repo.CancelQueuedDramaJobs(projectID, func(db *gorm.DB) *gorm.DB {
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

func (s *runtimeFixtureStore) CreateDramaCasts(casts []model.DramaCast) error {
	return runtimeFixtureStoreError(s.repo.CreateDramaCasts(casts))
}

func (s *runtimeFixtureStore) CreateDramaJobs(jobs []model.DramaJob) error {
	return runtimeFixtureStoreError(s.repo.CreateDramaJobs(jobs))
}

func (s *runtimeFixtureStore) CreateDramaProject(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes ...model.DramaEpisode) error {
	return runtimeFixtureStoreError(s.repo.CreateDramaProject(project, chapters, production, episodes...))
}

func (s *runtimeFixtureStore) CreateDramaTake(take *model.DramaTake) error {
	return runtimeFixtureStoreError(s.repo.CreateDramaTake(take))
}

func (s *runtimeFixtureStore) DeleteDramaCastLook(projectID, lookID string) error {
	return runtimeFixtureStoreError(s.repo.DeleteDramaCastLook(projectID, lookID))
}

func (s *runtimeFixtureStore) DeleteDramaEpisode(projectID, episodeID string, releaseChapterIDs []string, confirmed bool) error {
	return runtimeFixtureStoreError(s.repo.DeleteDramaEpisode(projectID, episodeID, releaseChapterIDs, confirmed))
}

func (s *runtimeFixtureStore) DeleteDramaProductionData(projectID string) error {
	return runtimeFixtureStoreError(s.repo.DeleteDramaProductionData(projectID))
}

func (s *runtimeFixtureStore) DeleteDramaShot(shot model.DramaShot) error {
	return runtimeFixtureStoreError(s.repo.DeleteDramaShot(shot))
}

func (s *runtimeFixtureStore) DramaBillingTotals(userID string, projectIDs []string) (map[string]DramaBillingTotals, error) {
	value0, err := s.repo.DramaBillingTotals(userID, projectIDs)
	converted := make(map[string]DramaBillingTotals, len(value0))
	for key, value := range value0 {
		converted[key] = DramaBillingTotals(value)
	}
	return converted, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) DramaCast(projectID string, id string) (*model.DramaCast, error) {
	value0, err := s.repo.DramaCast(projectID, id)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) DramaCasts(projectID string) ([]model.DramaCast, error) {
	value0, err := s.repo.DramaCasts(projectID)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) DramaChapterOutline(projectID string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChapterOutline(projectID)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) DramaChapterSummaries(projectID string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChapterSummaries(projectID)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) DramaChapters(projectID string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChapters(projectID)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) DramaChaptersByIDs(projectID string, ids []string) ([]model.ProjectUnit, error) {
	value0, err := s.repo.DramaChaptersByIDs(projectID, ids)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) DramaCoverResources(projectIDs []string, limit int) (map[string][]string, error) {
	value0, err := s.repo.DramaCoverResources(projectIDs, limit)
	return value0, runtimeFixtureStoreError(err)
}
