package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *runtimeFixtureStore) SetDramaSegmentTail(id string, revision int64, videoResourceID string, tailResourceID string) (bool, error) {
	value0, err := s.repo.SetDramaSegmentTail(id, revision, videoResourceID, tailResourceID)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) Task(id string) (*model.Task, error) {
	value0, err := s.repo.Task(id)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) TaskForUser(userID string, id string) (*model.Task, error) {
	value0, err := s.repo.TaskForUser(userID, id)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) TaskProjectIDs(userID string, ids []string) (map[string]string, error) {
	value0, err := s.repo.TaskProjectIDs(userID, ids)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) UpdateDramaCastFields(id string, fields json.RawMessage) error {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return err
	}
	return runtimeFixtureStoreError(s.repo.UpdateDramaCastFields(id, patch))
}

func (s *runtimeFixtureStore) UpdateDramaCastIf(id string, allowed []string, fields json.RawMessage) (bool, error) {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaCastIf(id, allowed, patch)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) UpdateDramaCastRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaCastRevision(id, revision, patch)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) UpdateDramaChapterSource(projectID, chapterID string, fields json.RawMessage) error {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return err
	}
	return runtimeFixtureStoreError(s.repo.UpdateDramaChapterSource(projectID, chapterID, patch))
}

func (s *runtimeFixtureStore) UpdateDramaEpisodeIfRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaEpisodeIfRevision(id, revision, patch)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) UpdateDramaEpisodeMeta(episodeID string, fields json.RawMessage) error {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return err
	}
	return runtimeFixtureStoreError(s.repo.UpdateDramaEpisodeMeta(episodeID, patch))
}

func (s *runtimeFixtureStore) UpdateDramaEpisodeUser(id string, fields json.RawMessage) error {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return err
	}
	return runtimeFixtureStoreError(s.repo.UpdateDramaEpisodeUser(id, patch))
}

func (s *runtimeFixtureStore) UpdateDramaProduction(projectID string, fields json.RawMessage) error {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return err
	}
	return runtimeFixtureStoreError(s.repo.UpdateDramaProduction(projectID, patch))
}

func (s *runtimeFixtureStore) UpdateDramaSegmentFields(id string, fields json.RawMessage) error {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return err
	}
	return runtimeFixtureStoreError(s.repo.UpdateDramaSegmentFields(id, patch))
}

func (s *runtimeFixtureStore) UpdateDramaSegmentRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaSegmentRevision(id, revision, patch)
	return value0, runtimeFixtureStoreError(err)
}

func (s *runtimeFixtureStore) UpdateDramaShotScript(shot model.DramaShot, fields json.RawMessage) error {
	patch, err := decodeFixturePatch(fields)
	if err != nil {
		return err
	}
	return runtimeFixtureStoreError(s.repo.UpdateDramaShotScript(shot, patch))
}
