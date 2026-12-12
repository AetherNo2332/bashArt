package store

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *Store) PendingDramaSegments(projectID string) ([]model.DramaSegment, error) {
	value0, err := s.repo.PendingDramaSegments(projectID)
	return value0, Error(err)
}

func (s *Store) PlatformSettledSubmissionCount(userID, application, operationPrefix string) (int64, error) {
	value0, err := s.repo.PlatformSettledSubmissionCount(userID, application, operationPrefix)
	return value0, Error(err)
}

func (s *Store) ProduceDramaChapters(projectID string, chapterIDs []string, episodes []model.DramaEpisode) error {
	return Error(s.repo.ProduceDramaChapters(projectID, chapterIDs, episodes))
}

func (s *Store) ProjectAssetLinks(projectID string) ([]model.ProjectAssetLink, error) {
	value0, err := s.repo.ProjectAssetLinks(projectID)
	return value0, Error(err)
}

func (s *Store) ProjectCanvasSummaries(userID string, projectID string) (json.RawMessage, error) {
	value0, err := s.repo.ProjectCanvasSummaries(userID, projectID)
	if err != nil {
		return nil, Error(err)
	}
	return json.Marshal(value0)
}

func (s *Store) ProjectForUser(userID string, id string) (*model.Project, error) {
	value0, err := s.repo.ProjectForUser(userID, id)
	return value0, Error(err)
}

func (s *Store) ProjectUnit(projectID string, id string) (*model.ProjectUnit, error) {
	value0, err := s.repo.ProjectUnit(projectID, id)
	return value0, Error(err)
}

func (s *Store) RecentDramaJobs(projectID string, limit int) ([]model.DramaJob, error) {
	value0, err := s.repo.RecentDramaJobs(projectID, limit)
	return value0, Error(err)
}

func (s *Store) RecentDramaSegmentJobs(projectID, episodeID string) ([]model.DramaJob, error) {
	value0, err := s.repo.RecentDramaSegmentJobs(projectID, episodeID)
	return value0, Error(err)
}

func (s *Store) RecordDramaJobCost(job *model.DramaJob, previousAttempts string) error {
	return Error(s.repo.RecordDramaJobCost(job, previousAttempts))
}

func (s *Store) ReopenDramaSegmentVideoJob(jobID, segmentID string) (bool, error) {
	value0, err := s.repo.ReopenDramaSegmentVideoJob(jobID, segmentID)
	return value0, Error(err)
}

func (s *Store) ReplaceDramaDraft(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes []model.DramaEpisode) error {
	return Error(s.repo.ReplaceDramaDraft(project, chapters, production, episodes))
}

func (s *Store) RequestDramaSegmentPrompts(projectID, episodeID string, indexes []int) (int, error) {
	value0, err := s.repo.RequestDramaSegmentPrompts(projectID, episodeID, indexes)
	return value0, Error(err)
}

func (s *Store) RequestDramaSegmentVideos(projectID, episodeID string, indexes []int, modelJSON *string) error {
	return Error(s.repo.RequestDramaSegmentVideos(projectID, episodeID, indexes, modelJSON))
}

func (s *Store) Resource(id string) (*model.Resource, error) {
	value0, err := s.repo.Resource(id)
	return value0, Error(err)
}

func (s *Store) ResourceForUser(userID string, id string) (*model.Resource, error) {
	value0, err := s.repo.ResourceForUser(userID, id)
	return value0, Error(err)
}

func (s *Store) ResourcesForUserIDs(userID string, resourceIDs []string) ([]model.Resource, error) {
	value0, err := s.repo.ResourcesForUserIDs(userID, resourceIDs)
	return value0, Error(err)
}

func (s *Store) RetryDramaResultJobs(projectID string) error {
	return Error(s.repo.RetryDramaResultJobs(projectID))
}

func (s *Store) RunningDramaProductions(limit int) ([]model.DramaProduction, error) {
	value0, err := s.repo.RunningDramaProductions(limit)
	return value0, Error(err)
}

func (s *Store) RunningTaskStages(userID string, ids []string) (map[string]string, error) {
	value0, err := s.repo.RunningTaskStages(userID, ids)
	return value0, Error(err)
}

func (s *Store) SaveDramaJob(job *model.DramaJob) error {
	return Error(s.repo.SaveDramaJob(job))
}

func (s *Store) SaveDramaProductionProgress(production *model.DramaProduction, expectedStatus string, statusChanged bool) error {
	return Error(s.repo.SaveDramaProductionProgress(production, expectedStatus, statusChanged))
}

func (s *Store) SaveDramaSegmentOverride(segment model.DramaSegment) error {
	return Error(s.repo.SaveDramaSegmentOverride(segment))
}

func (s *Store) SaveDramaSegmentReferenceFields(episodeID string, index int, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return Error(s.repo.SaveDramaSegmentReferenceFields(episodeID, index, patch))
}
