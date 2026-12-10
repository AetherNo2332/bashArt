package bootstrap

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

// Registration consumes the same supplied store. Completion adapters must pass
// their scoped transaction repository and configured scoped project writer.
type mediaAssetHost struct {
	repo  *repository.Repository
	svc   *Host
	media *taskapp.MediaRuntime
}

func (h mediaAssetHost) DecodeCheckpoint(t *model.Task) (*taskmod.MediaCheckpoint, error) {
	raw, err := h.media.DecodeCheckpoint(t)
	if err != nil {
		return nil, err
	}
	var c taskmod.MediaCheckpoint
	if err := decodeStep16MediaJSON(json.RawMessage(raw), &c); err != nil {
		return nil, err
	}
	return &c, nil
}
func (h mediaAssetHost) ResourcePolicy() (platform.RuntimeResourcePolicy, error) {
	p, e := h.svc.Platform().RuntimePolicy()
	return p.Resource, e
}
func (h mediaAssetHost) LinkAssetToProject(asset *model.Asset, id string, now time.Time) error {
	pos, e := h.repo.NextProjectAssetPosition(id, "")
	if e != nil {
		return e
	}
	_, e = h.repo.LinkProjectAsset(asset, nil, &model.ProjectAssetLink{ID: kernel.NewID(), ProjectID: id, AssetID: asset.ID, Position: pos, CreatedAt: now})
	return e
}
func registerRecoveredMedia(repo *repository.Repository, svc *Host, media *taskapp.MediaRuntime, t model.Task) error {
	if repo == nil || svc == nil || media == nil {
		return taskapp.ErrMediaUnavailable
	}
	return taskmod.RegisterRecoveredMediaAssets(repo, mediaAssetHost{repo, svc, media}, t)
}
func mediaProject(repo *repository.Repository, t *model.Task) (string, error) {
	return taskmod.MediaTaskProject(repo, t)
}
func audioOutputDuration(repo *repository.Repository, t model.Task) (int64, error) {
	return taskmod.AudioOutputDuration(repo, t)
}
