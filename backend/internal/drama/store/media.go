package store

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *Store) SetDramaSegmentTail(id string, revision int64, videoResourceID string, tailResourceID string) (bool, error) {
	value0, err := s.repo.SetDramaSegmentTail(id, revision, videoResourceID, tailResourceID)
	return value0, Error(err)
}

func (s *Store) Task(id string) (*model.Task, error) {
	value0, err := s.repo.Task(id)
	return value0, Error(err)
}

func (s *Store) TaskForUser(userID string, id string) (*model.Task, error) {
	value0, err := s.repo.TaskForUser(userID, id)
	return value0, Error(err)
}

func (s *Store) TaskProjectIDs(userID string, ids []string) (map[string]string, error) {
	value0, err := s.repo.TaskProjectIDs(userID, ids)
	return value0, Error(err)
}

func (s *Store) UpdateDramaCastFields(id string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return Error(s.repo.UpdateDramaCastFields(id, patch))
}

func (s *Store) UpdateDramaCastIf(id string, allowed []string, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaCastIf(id, allowed, patch)
	return value0, Error(err)
}

func (s *Store) UpdateDramaCastRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaCastRevision(id, revision, patch)
	return value0, Error(err)
}

func (s *Store) UpdateDramaChapterSource(projectID, chapterID string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return Error(s.repo.UpdateDramaChapterSource(projectID, chapterID, patch))
}

func (s *Store) UpdateDramaEpisodeIfRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaEpisodeIfRevision(id, revision, patch)
	return value0, Error(err)
}

func (s *Store) UpdateDramaEpisodeMeta(episodeID string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return Error(s.repo.UpdateDramaEpisodeMeta(episodeID, patch))
}

func (s *Store) UpdateDramaEpisodeUser(id string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return Error(s.repo.UpdateDramaEpisodeUser(id, patch))
}

func (s *Store) UpdateDramaProduction(projectID string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return Error(s.repo.UpdateDramaProduction(projectID, patch))
}

func (s *Store) UpdateDramaSegmentFields(id string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return Error(s.repo.UpdateDramaSegmentFields(id, patch))
}

func (s *Store) UpdateDramaSegmentRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaSegmentRevision(id, revision, patch)
	return value0, Error(err)
}

func (s *Store) UpdateDramaShotScript(shot model.DramaShot, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return Error(s.repo.UpdateDramaShotScript(shot, patch))
}
