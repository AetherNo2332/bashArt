package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *dramaIntegrationStore) PendingDramaSegments(projectID string) ([]model.DramaSegment, error) {
	value0, err := s.repo.PendingDramaSegments(projectID)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) PlatformSettledSubmissionCount(userID, application, operationPrefix string) (int64, error) {
	value0, err := s.repo.PlatformSettledSubmissionCount(userID, application, operationPrefix)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) ProduceDramaChapters(projectID string, chapterIDs []string, episodes []model.DramaEpisode) error {
	return dramaIntegrationStoreError(s.repo.ProduceDramaChapters(projectID, chapterIDs, episodes))
}

func (s *dramaIntegrationStore) ProjectAssetLinks(projectID string) ([]model.ProjectAssetLink, error) {
	value0, err := s.repo.ProjectAssetLinks(projectID)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) ProjectCanvasSummaries(userID string, projectID string) (json.RawMessage, error) {
	value0, err := s.repo.ProjectCanvasSummaries(userID, projectID)
	if err != nil {
		return nil, dramaIntegrationStoreError(err)
	}
	return json.Marshal(value0)
}

func (s *dramaIntegrationStore) ProjectForUser(userID string, id string) (*model.Project, error) {
	value0, err := s.repo.ProjectForUser(userID, id)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) ProjectUnit(projectID string, id string) (*model.ProjectUnit, error) {
	value0, err := s.repo.ProjectUnit(projectID, id)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) RecentDramaJobs(projectID string, limit int) ([]model.DramaJob, error) {
	value0, err := s.repo.RecentDramaJobs(projectID, limit)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) RecentDramaSegmentJobs(projectID, episodeID string) ([]model.DramaJob, error) {
	value0, err := s.repo.RecentDramaSegmentJobs(projectID, episodeID)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) RecordDramaJobCost(job *model.DramaJob, previousAttempts string) error {
	return dramaIntegrationStoreError(s.repo.RecordDramaJobCost(job, previousAttempts))
}

func (s *dramaIntegrationStore) ReopenDramaSegmentVideoJob(jobID, segmentID string) (bool, error) {
	value0, err := s.repo.ReopenDramaSegmentVideoJob(jobID, segmentID)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) ReplaceDramaDraft(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes []model.DramaEpisode) error {
	return dramaIntegrationStoreError(s.repo.ReplaceDramaDraft(project, chapters, production, episodes))
}

func (s *dramaIntegrationStore) RequestDramaSegmentPrompts(projectID, episodeID string, indexes []int) (int, error) {
	value0, err := s.repo.RequestDramaSegmentPrompts(projectID, episodeID, indexes)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) RequestDramaSegmentVideos(projectID, episodeID string, indexes []int, modelJSON *string) error {
	return dramaIntegrationStoreError(s.repo.RequestDramaSegmentVideos(projectID, episodeID, indexes, modelJSON))
}

func (s *dramaIntegrationStore) Resource(id string) (*model.Resource, error) {
	value0, err := s.repo.Resource(id)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) ResourceForUser(userID string, id string) (*model.Resource, error) {
	value0, err := s.repo.ResourceForUser(userID, id)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) ResourcesForUserIDs(userID string, resourceIDs []string) ([]model.Resource, error) {
	value0, err := s.repo.ResourcesForUserIDs(userID, resourceIDs)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) RetryDramaResultJobs(projectID string) error {
	return dramaIntegrationStoreError(s.repo.RetryDramaResultJobs(projectID))
}

func (s *dramaIntegrationStore) RunningDramaProductions(limit int) ([]model.DramaProduction, error) {
	value0, err := s.repo.RunningDramaProductions(limit)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) RunningTaskStages(userID string, ids []string) (map[string]string, error) {
	value0, err := s.repo.RunningTaskStages(userID, ids)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) SaveDramaJob(job *model.DramaJob) error {
	return dramaIntegrationStoreError(s.repo.SaveDramaJob(job))
}

func (s *dramaIntegrationStore) SaveDramaProductionProgress(production *model.DramaProduction, expectedStatus string, statusChanged bool) error {
	return dramaIntegrationStoreError(s.repo.SaveDramaProductionProgress(production, expectedStatus, statusChanged))
}

func (s *dramaIntegrationStore) SaveDramaSegmentOverride(segment model.DramaSegment) error {
	return dramaIntegrationStoreError(s.repo.SaveDramaSegmentOverride(segment))
}

func (s *dramaIntegrationStore) SaveDramaSegmentReferenceFields(episodeID string, index int, fields json.RawMessage) error {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return err
	}
	return dramaIntegrationStoreError(s.repo.SaveDramaSegmentReferenceFields(episodeID, index, patch))
}
