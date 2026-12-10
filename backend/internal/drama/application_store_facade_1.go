package drama

import (
	"yingce/backend/internal/model"
)

func (s *store) dramaEpisode(projectID string, id string) (*model.DramaEpisode, error) {
	return s.port.DramaEpisode(projectID, id)
}

func (s *store) dramaEpisodeCounts(projectIDs []string) (map[string][2]int64, error) {
	return s.port.DramaEpisodeCounts(projectIDs)
}

func (s *store) dramaEpisodes(projectID string) ([]model.DramaEpisode, error) {
	return s.port.DramaEpisodes(projectID)
}

func (s *store) dramaJob(projectID string, id string) (*model.DramaJob, error) {
	return s.port.DramaJob(projectID, id)
}

func (s *store) dramaJobCounts(projectID string) (map[string]int64, error) {
	return s.port.DramaJobCounts(projectID)
}

func (s *store) dramaJobsByStatus(projectID string, statuses ...string) ([]model.DramaJob, error) {
	return s.port.DramaJobsByStatus(projectID, statuses...)
}

func (s *store) dramaProduction(projectID string) (*model.DramaProduction, error) {
	return s.port.DramaProduction(projectID)
}

func (s *store) dramaProductionsForUser(userID string, projectIDs []string) (map[string]model.DramaProduction, error) {
	return s.port.DramaProductionsForUser(userID, projectIDs)
}

func (s *store) dramaProjectsPage(userID string, search string, status string, page int, pageSize int) ([]model.Project, int64, error) {
	return s.port.DramaProjectsPage(userID, search, status, page, pageSize)
}

func (s *store) dramaSegment(projectID string, id string) (*model.DramaSegment, error) {
	return s.port.DramaSegment(projectID, id)
}

func (s *store) dramaSegmentStats(projectID string) (map[string]DramaSegmentStat, error) {
	return s.port.DramaSegmentStats(projectID)
}

func (s *store) dramaSegments(episodeID string) ([]model.DramaSegment, error) {
	return s.port.DramaSegments(episodeID)
}

func (s *store) dramaShot(projectID string, id string) (*model.DramaShot, error) {
	return s.port.DramaShot(projectID, id)
}

func (s *store) dramaShots(episodeID string) ([]model.DramaShot, error) {
	return s.port.DramaShots(episodeID)
}

func (s *store) dramaShotsReferencingCast(projectID string, castID string) ([]model.DramaShot, error) {
	return s.port.DramaShotsReferencingCast(projectID, castID)
}

func (s *store) dramaStatusCounts(userID string) (map[string]int64, error) {
	return s.port.DramaStatusCounts(userID)
}

func (s *store) dramaTakes(projectID string, ownerID string, kind string, limit int) ([]model.DramaTake, error) {
	return s.port.DramaTakes(projectID, ownerID, kind, limit)
}

func (s *store) failedDramaCastErrors(projectID string) (map[string]string, error) {
	return s.port.FailedDramaCastErrors(projectID)
}

func (s *store) failedDramaSegments(projectID string, limit int) ([]model.DramaSegment, error) {
	return s.port.FailedDramaSegments(projectID, limit)
}

func (s *store) insertDramaShot(shot model.DramaShot) error {
	return s.port.InsertDramaShot(shot)
}

func (s *store) lastDramaEpisode(projectID string) (*model.DramaEpisode, error) {
	return s.port.LastDramaEpisode(projectID)
}

func (s *store) latestDramaJob(projectID string, kind string, episodeID string) (*model.DramaJob, error) {
	return s.port.LatestDramaJob(projectID, kind, episodeID)
}

func (s *store) markDramaSegmentVideoStale(episodeID string, index int) (bool, error) {
	return s.port.MarkDramaSegmentVideoStale(episodeID, index)
}

func (s *store) maxDramaEpisodeNumber(projectID string) (int, error) {
	return s.port.MaxDramaEpisodeNumber(projectID)
}
