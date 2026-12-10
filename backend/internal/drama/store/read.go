package store

import (
	"yingce/backend/internal/drama"
	"yingce/backend/internal/model"
)

func (s *Store) DramaEpisode(projectID string, id string) (*model.DramaEpisode, error) {
	value0, err := s.repo.DramaEpisode(projectID, id)
	return value0, Error(err)
}

func (s *Store) DramaEpisodeCounts(projectIDs []string) (map[string][2]int64, error) {
	value0, err := s.repo.DramaEpisodeCounts(projectIDs)
	return value0, Error(err)
}

func (s *Store) DramaEpisodes(projectID string) ([]model.DramaEpisode, error) {
	value0, err := s.repo.DramaEpisodes(projectID)
	return value0, Error(err)
}

func (s *Store) DramaJob(projectID string, id string) (*model.DramaJob, error) {
	value0, err := s.repo.DramaJob(projectID, id)
	return value0, Error(err)
}

func (s *Store) DramaJobCounts(projectID string) (map[string]int64, error) {
	value0, err := s.repo.DramaJobCounts(projectID)
	return value0, Error(err)
}

func (s *Store) DramaJobsByStatus(projectID string, statuses ...string) ([]model.DramaJob, error) {
	value0, err := s.repo.DramaJobsByStatus(projectID, statuses...)
	return value0, Error(err)
}

func (s *Store) DramaProduction(projectID string) (*model.DramaProduction, error) {
	value0, err := s.repo.DramaProduction(projectID)
	return value0, Error(err)
}

func (s *Store) DramaProductionsForUser(userID string, projectIDs []string) (map[string]model.DramaProduction, error) {
	value0, err := s.repo.DramaProductionsForUser(userID, projectIDs)
	return value0, Error(err)
}

func (s *Store) DramaProjectsPage(userID string, search string, status string, page int, pageSize int) ([]model.Project, int64, error) {
	value0, value1, err := s.repo.DramaProjectsPage(userID, search, status, page, pageSize)
	return value0, value1, Error(err)
}

func (s *Store) DramaSegment(projectID string, id string) (*model.DramaSegment, error) {
	value0, err := s.repo.DramaSegment(projectID, id)
	return value0, Error(err)
}

func (s *Store) DramaSegmentStats(projectID string) (map[string]drama.DramaSegmentStat, error) {
	value0, err := s.repo.DramaSegmentStats(projectID)
	converted := make(map[string]drama.DramaSegmentStat, len(value0))
	for key, value := range value0 {
		converted[key] = drama.DramaSegmentStat(value)
	}
	return converted, Error(err)
}

func (s *Store) DramaSegments(episodeID string) ([]model.DramaSegment, error) {
	value0, err := s.repo.DramaSegments(episodeID)
	return value0, Error(err)
}

func (s *Store) DramaShot(projectID string, id string) (*model.DramaShot, error) {
	value0, err := s.repo.DramaShot(projectID, id)
	return value0, Error(err)
}

func (s *Store) DramaShots(episodeID string) ([]model.DramaShot, error) {
	value0, err := s.repo.DramaShots(episodeID)
	return value0, Error(err)
}

func (s *Store) DramaShotsReferencingCast(projectID string, castID string) ([]model.DramaShot, error) {
	value0, err := s.repo.DramaShotsReferencingCast(projectID, castID)
	return value0, Error(err)
}

func (s *Store) DramaStatusCounts(userID string) (map[string]int64, error) {
	value0, err := s.repo.DramaStatusCounts(userID)
	return value0, Error(err)
}

func (s *Store) DramaTakes(projectID string, ownerID string, kind string, limit int) ([]model.DramaTake, error) {
	value0, err := s.repo.DramaTakes(projectID, ownerID, kind, limit)
	return value0, Error(err)
}

func (s *Store) FailedDramaCastErrors(projectID string) (map[string]string, error) {
	value0, err := s.repo.FailedDramaCastErrors(projectID)
	return value0, Error(err)
}

func (s *Store) FailedDramaSegments(projectID string, limit int) ([]model.DramaSegment, error) {
	value0, err := s.repo.FailedDramaSegments(projectID, limit)
	return value0, Error(err)
}

func (s *Store) InsertDramaShot(shot model.DramaShot) error {
	return Error(s.repo.InsertDramaShot(shot))
}

func (s *Store) LastDramaEpisode(projectID string) (*model.DramaEpisode, error) {
	value0, err := s.repo.LastDramaEpisode(projectID)
	return value0, Error(err)
}

func (s *Store) LatestDramaJob(projectID string, kind string, episodeID string) (*model.DramaJob, error) {
	value0, err := s.repo.LatestDramaJob(projectID, kind, episodeID)
	return value0, Error(err)
}

func (s *Store) MarkDramaSegmentVideoStale(episodeID string, index int) (bool, error) {
	value0, err := s.repo.MarkDramaSegmentVideoStale(episodeID, index)
	return value0, Error(err)
}

func (s *Store) MaxDramaEpisodeNumber(projectID string) (int, error) {
	value0, err := s.repo.MaxDramaEpisodeNumber(projectID)
	return value0, Error(err)
}
