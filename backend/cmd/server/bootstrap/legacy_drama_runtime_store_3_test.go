package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *dramaIntegrationStore) SetDramaSegmentTail(id string, revision int64, videoResourceID string, tailResourceID string) (bool, error) {
	value0, err := s.repo.SetDramaSegmentTail(id, revision, videoResourceID, tailResourceID)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) Task(id string) (*model.Task, error) {
	value0, err := s.repo.Task(id)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) TaskForUser(userID string, id string) (*model.Task, error) {
	value0, err := s.repo.TaskForUser(userID, id)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) TaskProjectIDs(userID string, ids []string) (map[string]string, error) {
	value0, err := s.repo.TaskProjectIDs(userID, ids)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) UpdateDramaCastFields(id string, fields json.RawMessage) error {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return err
	}
	return dramaIntegrationStoreError(s.repo.UpdateDramaCastFields(id, patch))
}

func (s *dramaIntegrationStore) UpdateDramaCastIf(id string, allowed []string, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaCastIf(id, allowed, patch)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) UpdateDramaCastRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaCastRevision(id, revision, patch)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) UpdateDramaChapterSource(projectID, chapterID string, fields json.RawMessage) error {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return err
	}
	return dramaIntegrationStoreError(s.repo.UpdateDramaChapterSource(projectID, chapterID, patch))
}

func (s *dramaIntegrationStore) UpdateDramaEpisodeIfRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaEpisodeIfRevision(id, revision, patch)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) UpdateDramaEpisodeMeta(episodeID string, fields json.RawMessage) error {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return err
	}
	return dramaIntegrationStoreError(s.repo.UpdateDramaEpisodeMeta(episodeID, patch))
}

func (s *dramaIntegrationStore) UpdateDramaEpisodeUser(id string, fields json.RawMessage) error {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return err
	}
	return dramaIntegrationStoreError(s.repo.UpdateDramaEpisodeUser(id, patch))
}

func (s *dramaIntegrationStore) UpdateDramaProduction(projectID string, fields json.RawMessage) error {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return err
	}
	return dramaIntegrationStoreError(s.repo.UpdateDramaProduction(projectID, patch))
}

func (s *dramaIntegrationStore) UpdateDramaSegmentFields(id string, fields json.RawMessage) error {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return err
	}
	return dramaIntegrationStoreError(s.repo.UpdateDramaSegmentFields(id, patch))
}

func (s *dramaIntegrationStore) UpdateDramaSegmentRevision(id string, revision int64, fields json.RawMessage) (bool, error) {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return false, err
	}
	value0, err := s.repo.UpdateDramaSegmentRevision(id, revision, patch)
	return value0, dramaIntegrationStoreError(err)
}

func (s *dramaIntegrationStore) UpdateDramaShotScript(shot model.DramaShot, fields json.RawMessage) error {
	patch, err := decodeDramaIntegrationPatch(fields)
	if err != nil {
		return err
	}
	return dramaIntegrationStoreError(s.repo.UpdateDramaShotScript(shot, patch))
}
