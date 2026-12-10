package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *store) setDramaSegmentTail(id string, revision int64, videoResourceID string, tailResourceID string) (bool, error) {
	return s.port.SetDramaSegmentTail(id, revision, videoResourceID, tailResourceID)
}

func (s *store) task(id string) (*model.Task, error) {
	return s.port.Task(id)
}

func (s *store) taskForUser(userID string, id string) (*model.Task, error) {
	return s.port.TaskForUser(userID, id)
}

func (s *store) taskProjectIDs(userID string, ids []string) (map[string]string, error) {
	return s.port.TaskProjectIDs(userID, ids)
}

func (s *store) updateDramaCastFields(id string, fields map[string]any) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return s.port.UpdateDramaCastFields(id, raw)
}

func (s *store) updateDramaCastIf(id string, allowed []string, fields map[string]any) (bool, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return false, err
	}
	return s.port.UpdateDramaCastIf(id, allowed, raw)
}

func (s *store) updateDramaCastRevision(id string, revision int64, fields map[string]any) (bool, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return false, err
	}
	return s.port.UpdateDramaCastRevision(id, revision, raw)
}

func (s *store) updateDramaChapterSource(projectID, chapterID string, fields map[string]any) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return s.port.UpdateDramaChapterSource(projectID, chapterID, raw)
}

func (s *store) updateDramaEpisodeIfRevision(id string, revision int64, fields map[string]any) (bool, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return false, err
	}
	return s.port.UpdateDramaEpisodeIfRevision(id, revision, raw)
}

func (s *store) updateDramaEpisodeMeta(episodeID string, fields map[string]any) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return s.port.UpdateDramaEpisodeMeta(episodeID, raw)
}

func (s *store) updateDramaEpisodeUser(id string, fields map[string]any) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return s.port.UpdateDramaEpisodeUser(id, raw)
}

func (s *store) updateDramaProduction(projectID string, fields map[string]any) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return s.port.UpdateDramaProduction(projectID, raw)
}

func (s *store) updateDramaSegmentFields(id string, fields map[string]any) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return s.port.UpdateDramaSegmentFields(id, raw)
}

func (s *store) updateDramaSegmentRevision(id string, revision int64, fields map[string]any) (bool, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return false, err
	}
	return s.port.UpdateDramaSegmentRevision(id, revision, raw)
}

func (s *store) updateDramaShotScript(shot model.DramaShot, fields map[string]any) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return s.port.UpdateDramaShotScript(shot, raw)
}
