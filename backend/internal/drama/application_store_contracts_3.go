package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

type StorePart3 interface {
	SetDramaSegmentTail(id string, revision int64, videoResourceID string, tailResourceID string) (bool, error)
	Task(id string) (*model.Task, error)
	TaskForUser(userID string, id string) (*model.Task, error)
	TaskProjectIDs(userID string, ids []string) (map[string]string, error)
	UpdateDramaCastFields(id string, fields json.RawMessage) error
	UpdateDramaCastIf(id string, allowed []string, fields json.RawMessage) (bool, error)
	UpdateDramaCastRevision(id string, revision int64, fields json.RawMessage) (bool, error)
	UpdateDramaChapterSource(projectID, chapterID string, fields json.RawMessage) error
	UpdateDramaEpisodeIfRevision(id string, revision int64, fields json.RawMessage) (bool, error)
	UpdateDramaEpisodeMeta(episodeID string, fields json.RawMessage) error
	UpdateDramaEpisodeUser(id string, fields json.RawMessage) error
	UpdateDramaProduction(projectID string, fields json.RawMessage) error
	UpdateDramaSegmentFields(id string, fields json.RawMessage) error
	UpdateDramaSegmentRevision(id string, revision int64, fields json.RawMessage) (bool, error)
	UpdateDramaShotScript(shot model.DramaShot, fields json.RawMessage) error
}
