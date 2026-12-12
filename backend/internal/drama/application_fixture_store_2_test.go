package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *runtimeFixtureStore) PendingDramaSegments(projectID string) ([]model.DramaSegment, error) {
	value0, err := s.repo.PendingDramaSegments(projectID)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) PlatformSettledSubmissionCount(userID, application, operationPrefix string) (int64, error) {
	value0, err := s.repo.PlatformSettledSubmissionCount(userID, application, operationPrefix)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) ProduceDramaChapters(projectID string, chapterIDs []string, episodes []model.DramaEpisode) error {
	return runtimeFixtureStoreError(s.repo.ProduceDramaChapters(projectID, chapterIDs, episodes))
}

func (s *runtimeFixtureStore) ProjectAssetLinks(projectID string) ([]model.ProjectAssetLink, error) {
	value0, err := s.repo.ProjectAssetLinks(projectID)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) ProjectCanvasSummaries(userID string, projectID string) (json.RawMessage, error) {
	value0, err := s.repo.ProjectCanvasSummaries(userID, projectID)
	if err != nil {
		return nil, runtimeFixtureStoreError(err)
	}
	return json.Marshal(value0)
}

func (s *runtimeFixtureStore) ProjectForUser(userID string, id string) (*model.Project, error) {
	value0, err := s.repo.ProjectForUser(userID, id)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) ProjectUnit(projectID string, id string) (*model.ProjectUnit, error) {
	value0, err := s.repo.ProjectUnit(projectID, id)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) RecentDramaJobs(projectID string, limit int) ([]model.DramaJob, error) {
	value0, err := s.repo.RecentDramaJobs(projectID, limit)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) RecentDramaSegmentJobs(projectID, episodeID string) ([]model.DramaJob, error) {
	value0, err := s.repo.RecentDramaSegmentJobs(projectID, episodeID)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) RecordDramaJobCost(job *model.DramaJob, previousAttempts string) error {
	return runtimeFixtureStoreError(s.repo.RecordDramaJobCost(job, previousAttempts))
}

func (s *runtimeFixtureStore) ReopenDramaSegmentVideoJob(jobID, segmentID string) (bool, error) {
	value0, err := s.repo.ReopenDramaSegmentVideoJob(jobID, segmentID)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) ReplaceDramaDraft(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes []model.DramaEpisode) error {
	return runtimeFixtureStoreError(s.repo.ReplaceDramaDraft(project, chapters, production, episodes))
}

func (s *runtimeFixtureStore) RequestDramaSegmentPrompts(projectID, episodeID string, indexes []int) (int, error) {
	value0, err := s.repo.RequestDramaSegmentPrompts(projectID, episodeID, indexes)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) RequestDramaSegmentVideos(projectID, episodeID string, indexes []int, modelJSON *string) error {
	return runtimeFixtureStoreError(s.repo.RequestDramaSegmentVideos(projectID, episodeID, indexes, modelJSON))
}

func (s *runtimeFixtureStore) Resource(id string) (*model.Resource, error) {
	value0, err := s.repo.Resource(id)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) ResourceForUser(userID string, id string) (*model.Resource, error) {
	value0, err := s.repo.ResourceForUser(userID, id)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) ResourcesForUserIDs(userID string, resourceIDs []string) ([]model.Resource, error) {
	value0, err := s.repo.ResourcesForUserIDs(userID, resourceIDs)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) RetryDramaResultJobs(projectID string) error {
	return runtimeFixtureStoreError(s.repo.RetryDramaResultJobs(projectID))
}

func (s *runtimeFixtureStore) RunningDramaProductions(limit int) ([]model.DramaProduction, error) {
	value0, err := s.repo.RunningDramaProductions(limit)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) RunningTaskStages(userID string, ids []string) (map[string]string, error) {
	value0, err := s.repo.RunningTaskStages(userID, ids)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) SaveDramaJob(job *model.DramaJob) error {
	return runtimeFixtureStoreError(s.repo.SaveDramaJob(job))
}

func (s *runtimeFixtureStore) SaveDramaProductionProgress(production *model.DramaProduction, expectedStatus string, statusChanged bool) error {
	return runtimeFixtureStoreError(s.repo.SaveDramaProductionProgress(production, expectedStatus, statusChanged))
}

func (s *runtimeFixtureStore) SaveDramaSegmentOverride(segment model.DramaSegment) error {
	return runtimeFixtureStoreError(s.repo.SaveDramaSegmentOverride(segment))
}

func (s *runtimeFixtureStore) SaveDramaSegmentReferenceFields(episodeID string, index int, fields json.RawMessage) error {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return err
	}
	return runtimeFixtureStoreError(s.repo.SaveDramaSegmentReferenceFields(episodeID, index, patch))
}
