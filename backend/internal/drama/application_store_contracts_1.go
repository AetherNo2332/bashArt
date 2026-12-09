package drama

import (
	"yingce/backend/internal/model"
)

type StorePart1 interface {
	DramaEpisode(projectID string, id string) (*model.DramaEpisode, error)
	DramaEpisodeCounts(projectIDs []string) (map[string][2]int64, error)
	DramaEpisodes(projectID string) ([]model.DramaEpisode, error)
	DramaJob(projectID string, id string) (*model.DramaJob, error)
	DramaJobCounts(projectID string) (map[string]int64, error)
	DramaJobsByStatus(projectID string, statuses ...string) ([]model.DramaJob, error)
	DramaProduction(projectID string) (*model.DramaProduction, error)
	DramaProductionsForUser(userID string, projectIDs []string) (map[string]model.DramaProduction, error)
	DramaProjectsPage(userID string, search string, status string, page int, pageSize int) ([]model.Project, int64, error)
	DramaSegment(projectID string, id string) (*model.DramaSegment, error)
	DramaSegmentStats(projectID string) (map[string]DramaSegmentStat, error)
	DramaSegments(episodeID string) ([]model.DramaSegment, error)
	DramaShot(projectID string, id string) (*model.DramaShot, error)
	DramaShots(episodeID string) ([]model.DramaShot, error)
	DramaShotsReferencingCast(projectID string, castID string) ([]model.DramaShot, error)
	DramaStatusCounts(userID string) (map[string]int64, error)
	DramaTakes(projectID string, ownerID string, kind string, limit int) ([]model.DramaTake, error)
	FailedDramaCastErrors(projectID string) (map[string]string, error)
	FailedDramaSegments(projectID string, limit int) ([]model.DramaSegment, error)
	InsertDramaShot(shot model.DramaShot) error
	LastDramaEpisode(projectID string) (*model.DramaEpisode, error)
	LatestDramaJob(projectID string, kind string, episodeID string) (*model.DramaJob, error)
	MarkDramaSegmentVideoStale(episodeID string, index int) (bool, error)
	MaxDramaEpisodeNumber(projectID string) (int, error)
}
