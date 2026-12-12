package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

type StorePart2 interface {
	PendingDramaSegments(projectID string) ([]model.DramaSegment, error)
	PlatformSettledSubmissionCount(userID, application, operationPrefix string) (int64, error)
	ProduceDramaChapters(projectID string, chapterIDs []string, episodes []model.DramaEpisode) error
	ProjectAssetLinks(projectID string) ([]model.ProjectAssetLink, error)
	ProjectCanvasSummaries(userID string, projectID string) (json.RawMessage, error)
	ProjectForUser(userID string, id string) (*model.Project, error)
	ProjectUnit(projectID string, id string) (*model.ProjectUnit, error)
	RecentDramaJobs(projectID string, limit int) ([]model.DramaJob, error)
	RecentDramaSegmentJobs(projectID, episodeID string) ([]model.DramaJob, error)
	RecordDramaJobCost(job *model.DramaJob, previousAttempts string) error
	ReopenDramaSegmentVideoJob(jobID, segmentID string) (bool, error)
	ReplaceDramaDraft(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes []model.DramaEpisode) error
	RequestDramaSegmentPrompts(projectID, episodeID string, indexes []int) (int, error)
	RequestDramaSegmentVideos(projectID, episodeID string, indexes []int, modelJSON *string) error
	Resource(id string) (*model.Resource, error)
	ResourceForUser(userID string, id string) (*model.Resource, error)
	ResourcesForUserIDs(userID string, resourceIDs []string) ([]model.Resource, error)
	RetryDramaResultJobs(projectID string) error
	RunningDramaProductions(limit int) ([]model.DramaProduction, error)
	RunningTaskStages(userID string, ids []string) (map[string]string, error)
	SaveDramaJob(job *model.DramaJob) error
	SaveDramaProductionProgress(production *model.DramaProduction, expectedStatus string, statusChanged bool) error
	SaveDramaSegmentOverride(segment model.DramaSegment) error
	SaveDramaSegmentReferenceFields(episodeID string, index int, fields json.RawMessage) error
}
