package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *dramaStore) PendingDramaSegments(projectID string) ([]model.DramaSegment, error) {
	value0, err := s.repo.PendingDramaSegments(projectID)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) PlatformSettledSubmissionCount(userID, application, operationPrefix string) (int64, error) {
	value0, err := s.repo.PlatformSettledSubmissionCount(userID, application, operationPrefix)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) ProduceDramaChapters(projectID string, chapterIDs []string, episodes []model.DramaEpisode) error {
	return dramaStoreError(s.repo.ProduceDramaChapters(projectID, chapterIDs, episodes))
}

func (s *dramaStore) ProjectAssetLinks(projectID string) ([]model.ProjectAssetLink, error) {
	value0, err := s.repo.ProjectAssetLinks(projectID)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) ProjectCanvasSummaries(userID string, projectID string) (json.RawMessage, error) {
	value0, err := s.repo.ProjectCanvasSummaries(userID, projectID)
	if err != nil {
		return nil, dramaStoreError(err)
	}
	return json.Marshal(value0)
}

func (s *dramaStore) ProjectForUser(userID string, id string) (*model.Project, error) {
	value0, err := s.repo.ProjectForUser(userID, id)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) ProjectUnit(projectID string, id string) (*model.ProjectUnit, error) {
	value0, err := s.repo.ProjectUnit(projectID, id)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) RecentDramaJobs(projectID string, limit int) ([]model.DramaJob, error) {
	value0, err := s.repo.RecentDramaJobs(projectID, limit)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) RecentDramaSegmentJobs(projectID, episodeID string) ([]model.DramaJob, error) {
	value0, err := s.repo.RecentDramaSegmentJobs(projectID, episodeID)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) RecordDramaJobCost(job *model.DramaJob, previousAttempts string) error {
	return dramaStoreError(s.repo.RecordDramaJobCost(job, previousAttempts))
}

func (s *dramaStore) ReopenDramaSegmentVideoJob(jobID, segmentID string) (bool, error) {
	value0, err := s.repo.ReopenDramaSegmentVideoJob(jobID, segmentID)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) ReplaceDramaDraft(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes []model.DramaEpisode) error {
	return dramaStoreError(s.repo.ReplaceDramaDraft(project, chapters, production, episodes))
}

func (s *dramaStore) RequestDramaSegmentPrompts(projectID, episodeID string, indexes []int) (int, error) {
	value0, err := s.repo.RequestDramaSegmentPrompts(projectID, episodeID, indexes)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) RequestDramaSegmentVideos(projectID, episodeID string, indexes []int, modelJSON *string) error {
	return dramaStoreError(s.repo.RequestDramaSegmentVideos(projectID, episodeID, indexes, modelJSON))
}

func (s *dramaStore) Resource(id string) (*model.Resource, error) {
	value0, err := s.repo.Resource(id)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) ResourceForUser(userID string, id string) (*model.Resource, error) {
	value0, err := s.repo.ResourceForUser(userID, id)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) ResourcesForUserIDs(userID string, resourceIDs []string) ([]model.Resource, error) {
	value0, err := s.repo.ResourcesForUserIDs(userID, resourceIDs)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) RetryDramaResultJobs(projectID string) error {
	return dramaStoreError(s.repo.RetryDramaResultJobs(projectID))
}

func (s *dramaStore) RunningDramaProductions(limit int) ([]model.DramaProduction, error) {
	value0, err := s.repo.RunningDramaProductions(limit)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) RunningTaskStages(userID string, ids []string) (map[string]string, error) {
	value0, err := s.repo.RunningTaskStages(userID, ids)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) SaveDramaJob(job *model.DramaJob) error {
	return dramaStoreError(s.repo.SaveDramaJob(job))
}

func (s *dramaStore) SaveDramaProductionProgress(production *model.DramaProduction, expectedStatus string, statusChanged bool) error {
	return dramaStoreError(s.repo.SaveDramaProductionProgress(production, expectedStatus, statusChanged))
}

func (s *dramaStore) SaveDramaSegmentOverride(segment model.DramaSegment) error {
	return dramaStoreError(s.repo.SaveDramaSegmentOverride(segment))
}

func (s *dramaStore) SaveDramaSegmentReferenceFields(episodeID string, index int, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return dramaStoreError(s.repo.SaveDramaSegmentReferenceFields(episodeID, index, patch))
}
