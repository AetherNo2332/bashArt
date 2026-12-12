package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *store) pendingDramaSegments(projectID string) ([]model.DramaSegment, error) {
	return s.port.PendingDramaSegments(projectID)
}

func (s *store) platformSettledSubmissionCount(userID, application, operationPrefix string) (int64, error) {
	return s.port.PlatformSettledSubmissionCount(userID, application, operationPrefix)
}

func (s *store) produceDramaChapters(projectID string, chapterIDs []string, episodes []model.DramaEpisode) error {
	return s.port.ProduceDramaChapters(projectID, chapterIDs, episodes)
}

func (s *store) projectAssetLinks(projectID string) ([]model.ProjectAssetLink, error) {
	return s.port.ProjectAssetLinks(projectID)
}

func (s *store) projectCanvasSummaries(userID string, projectID string) ([]model.CanvasProject, error) {
	raw, err := s.port.ProjectCanvasSummaries(userID, projectID)
	if err != nil {
		return nil, err
	}
	var rows []model.CanvasProject
	if err := decodeJSON(raw, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *store) projectForUser(userID string, id string) (*model.Project, error) {
	return s.port.ProjectForUser(userID, id)
}

func (s *store) projectUnit(projectID string, id string) (*model.ProjectUnit, error) {
	return s.port.ProjectUnit(projectID, id)
}

func (s *store) recentDramaJobs(projectID string, limit int) ([]model.DramaJob, error) {
	return s.port.RecentDramaJobs(projectID, limit)
}

func (s *store) recentDramaSegmentJobs(projectID, episodeID string) ([]model.DramaJob, error) {
	return s.port.RecentDramaSegmentJobs(projectID, episodeID)
}

func (s *store) recordDramaJobCost(job *model.DramaJob, previousAttempts string) error {
	return s.port.RecordDramaJobCost(job, previousAttempts)
}

func (s *store) reopenDramaSegmentVideoJob(jobID, segmentID string) (bool, error) {
	return s.port.ReopenDramaSegmentVideoJob(jobID, segmentID)
}

func (s *store) replaceDramaDraft(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes []model.DramaEpisode) error {
	return s.port.ReplaceDramaDraft(project, chapters, production, episodes)
}

func (s *store) requestDramaSegmentPrompts(projectID, episodeID string, indexes []int) (int, error) {
	return s.port.RequestDramaSegmentPrompts(projectID, episodeID, indexes)
}

func (s *store) requestDramaSegmentVideos(projectID, episodeID string, indexes []int, modelJSON *string) error {
	return s.port.RequestDramaSegmentVideos(projectID, episodeID, indexes, modelJSON)
}

func (s *store) resource(id string) (*model.Resource, error) {
	return s.port.Resource(id)
}

func (s *store) resourceForUser(userID string, id string) (*model.Resource, error) {
	return s.port.ResourceForUser(userID, id)
}

func (s *store) resourcesForUserIDs(userID string, resourceIDs []string) ([]model.Resource, error) {
	return s.port.ResourcesForUserIDs(userID, resourceIDs)
}

func (s *store) retryDramaResultJobs(projectID string) error {
	return s.port.RetryDramaResultJobs(projectID)
}

func (s *store) runningDramaProductions(limit int) ([]model.DramaProduction, error) {
	return s.port.RunningDramaProductions(limit)
}

func (s *store) runningTaskStages(userID string, ids []string) (map[string]string, error) {
	return s.port.RunningTaskStages(userID, ids)
}

func (s *store) saveDramaJob(job *model.DramaJob) error {
	return s.port.SaveDramaJob(job)
}

func (s *store) saveDramaProductionProgress(production *model.DramaProduction, expectedStatus string, statusChanged bool) error {
	return s.port.SaveDramaProductionProgress(production, expectedStatus, statusChanged)
}

func (s *store) saveDramaSegmentOverride(segment model.DramaSegment) error {
	return s.port.SaveDramaSegmentOverride(segment)
}

func (s *store) saveDramaSegmentReferenceFields(episodeID string, index int, fields map[string]any) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return s.port.SaveDramaSegmentReferenceFields(episodeID, index, raw)
}
