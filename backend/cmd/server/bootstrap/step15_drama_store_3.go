package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *dramaStore) SetDramaSegmentTail(id string, revision int64, videoResourceID string, tailResourceID string) (bool, error) {
	value0, err := s.repo.SetDramaSegmentTail(id, revision, videoResourceID, tailResourceID)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) Task(id string) (*model.Task, error) {
	value0, err := s.repo.Task(id)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) TaskForUser(userID string, id string) (*model.Task, error) {
	value0, err := s.repo.TaskForUser(userID, id)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) TaskProjectIDs(userID string, ids []string) (map[string]string, error) {
	value0, err := s.repo.TaskProjectIDs(userID, ids)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) UpdateDramaCastFields(id string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return dramaStoreError(s.repo.UpdateDramaCastFields(id, patch))
}

func (s *dramaStore) UpdateDramaCastIf(id string, allowed []string, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaCastIf(id, allowed, patch)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) UpdateDramaCastRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaCastRevision(id, revision, patch)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) UpdateDramaChapterSource(projectID, chapterID string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return dramaStoreError(s.repo.UpdateDramaChapterSource(projectID, chapterID, patch))
}

func (s *dramaStore) UpdateDramaEpisodeIfRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaEpisodeIfRevision(id, revision, patch)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) UpdateDramaEpisodeMeta(episodeID string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return dramaStoreError(s.repo.UpdateDramaEpisodeMeta(episodeID, patch))
}

func (s *dramaStore) UpdateDramaEpisodeUser(id string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return dramaStoreError(s.repo.UpdateDramaEpisodeUser(id, patch))
}

func (s *dramaStore) UpdateDramaProduction(projectID string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return dramaStoreError(s.repo.UpdateDramaProduction(projectID, patch))
}

func (s *dramaStore) UpdateDramaSegmentFields(id string, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return dramaStoreError(s.repo.UpdateDramaSegmentFields(id, patch))
}

func (s *dramaStore) UpdateDramaSegmentRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaSegmentRevision(id, revision, patch)
	return value0, dramaStoreError(err)
}

func (s *dramaStore) UpdateDramaShotScript(shot model.DramaShot, fields json.RawMessage) error {
	patch, err := decodeDramaPatch(fields)
	if err != nil {
		return err
	}
	return dramaStoreError(s.repo.UpdateDramaShotScript(shot, patch))
}
