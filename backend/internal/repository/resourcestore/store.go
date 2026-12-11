// Package resourcestore adapts repository resource, reference and user OSS
// persistence to the resource store ports. It owns the resource sentinel
// mapping so the capability package never imports repository or gorm.
package resourcestore

import (
	"errors"

	"gorm.io/gorm"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
	storagemap "yingce/backend/internal/storage/store"
)

// SaveLimits resolves the per-user storage accounting limits before a ready
// resource row is written. The production owner is the storage application.
type SaveLimits interface {
	ResourceSaveLimits(string) (storage.ResourceSaveLimits, error)
}

// Store keeps every resource write, reference read and outbox on the repository
// supplied by the caller, including task completion transactions. The handle
// may be root or transaction scoped; callers own that choice.
type Store struct {
	*repository.Repository
	limits SaveLimits
}

var _ resource.Store = (*Store)(nil)

// New returns a store over repo. limits supplies the storage accounting caps;
// a nil limits owner makes SaveReady fail closed with resource.ErrUnavailable.
func New(repo *repository.Repository, limits SaveLimits) *Store {
	return &Store{Repository: repo, limits: limits}
}

type mappedError struct {
	cause  error
	target error
}

func (e *mappedError) Error() string        { return e.cause.Error() }
func (e *mappedError) Unwrap() error        { return e.cause }
func (e *mappedError) Is(target error) bool { return target == e.target }

// MapError keeps the original text and unwrap chain while exposing the resource
// sentinel through errors.Is. Mapping order decides the target when a cause
// matches more than one entry.
func MapError(err error) error {
	for _, pair := range [][2]error{
		{gorm.ErrRecordNotFound, resource.ErrNotFound},
		{storage.ErrNotFound, resource.ErrNotFound},
		{repository.ErrCanvasHistoryResourceReferenced, resource.ErrHistoryReferenced},
	} {
		if errors.Is(err, pair[0]) {
			return &mappedError{cause: err, target: pair[1]}
		}
	}
	return err
}

func (s *Store) Resource(id string) (*model.Resource, error) {
	v, e := s.Repository.Resource(id)
	return v, MapError(e)
}

func (s *Store) ResourceForUser(userID, id string) (*model.Resource, error) {
	v, e := s.Repository.ResourceForUser(userID, id)
	return v, MapError(e)
}

func (s *Store) ResourceByUploadKey(userID, key string) (*model.Resource, error) {
	v, e := s.Repository.ResourceByUploadKey(userID, key)
	return v, MapError(e)
}

func (s *Store) SaveReady(row *model.Resource, reservation string) error {
	if s == nil || s.Repository == nil || storage.NilPort(s.limits) {
		return resource.ErrUnavailable
	}
	limits, err := s.limits.ResourceSaveLimits(row.UserID)
	if err != nil {
		return err
	}
	return storage.UploadReservationError(storagemap.MapError(s.Repository.SaveResourceWithinStorageLimit(row, limits.StoredLimit, limits.DailyLimit, reservation)))
}

func (s *Store) DeleteAssetsAndResources(userID string, assetIDs, resourceIDs []string, jobs []model.ResourceDeletionJob, purge bool) error {
	return MapError(s.Repository.DeleteAssetsAndResources(userID, assetIDs, resourceIDs, jobs, purge))
}

func (s *Store) AssetBusinessReferences(userID, id string) ([]assets.DirectReference, error) {
	rows, err := s.Repository.AssetBusinessReferences(userID, id)
	if err != nil {
		return nil, err
	}
	return directReferences(rows), nil
}

func directReferences(rows []repository.ResourceDirectReference) []assets.DirectReference {
	values := make([]assets.DirectReference, 0, len(rows))
	for _, r := range rows {
		values = append(values, assets.DirectReference{ResourceID: r.ResourceID, Kind: r.Kind, ID: r.ID, Title: r.Title})
	}
	return values
}

func referenceProjection(row repository.ResourceReferenceSnapshot) assets.ReferenceSnapshot {
	value := assets.ReferenceSnapshot{Direct: directReferences(row.Direct), Documents: make([]assets.DocumentReference, 0, len(row.Documents))}
	for _, r := range row.Documents {
		value.Documents = append(value.Documents, assets.DocumentReference{Kind: r.Kind, ID: r.ID, Title: r.Title, TaskStatus: string(r.TaskStatus), PrimaryJSON: r.PrimaryJSON, SecondaryJSON: r.SecondaryJSON})
	}
	return value
}

func (s *Store) ReferenceSnapshot(userID string, assetIDs, ownedIDs []string, purge bool) (assets.ReferenceSnapshot, error) {
	var row repository.ResourceReferenceSnapshot
	var err error
	if purge {
		row, err = s.Repository.OtherAssetResourceReferences(userID, assetIDs)
		if err == nil {
			var refs []repository.ResourceDirectReference
			refs, err = s.Repository.DramaResourceReferences(userID, ownedIDs)
			row.Direct = append(row.Direct, refs...)
		}
	} else {
		row, err = s.Repository.ResourceReferenceSnapshotExcludingAssets(userID, assetIDs, ownedIDs)
	}
	if err != nil {
		return assets.ReferenceSnapshot{}, err
	}
	return referenceProjection(row), nil
}

func (s *Store) ResourceReferenceSnapshot(userID, excludingID string, ids []string) (assets.ReferenceSnapshot, error) {
	row, err := s.Repository.ResourceReferenceSnapshot(userID, excludingID, ids)
	if err != nil {
		return assets.ReferenceSnapshot{}, err
	}
	return referenceProjection(row), nil
}

func (s *Store) FinishResourceOffloadJob(id, owner string, status model.ResourceOffloadStatus, finish resource.FinishOffload) error {
	updates := map[string]any{}
	if finish.ErrorCode != nil {
		updates["last_error_code"] = *finish.ErrorCode
	}
	if finish.Error != nil {
		updates["last_error"] = *finish.Error
	}
	if finish.LocalPlaybackKey != nil {
		updates["local_playback_key"] = *finish.LocalPlaybackKey
	}
	if finish.LocalDeleteAfter != nil {
		updates["local_delete_after"] = finish.LocalDeleteAfter
	}
	return s.Repository.FinishResourceOffloadJob(id, owner, status, updates)
}

// LatestUserSetting returns the newest user OSS setting row. Missing rows map
// to resource.ErrNotFound so the capability adapter can supply defaults.
func (s *Store) LatestUserSetting(userID string) (*model.UserOSSSetting, error) {
	value, err := s.Repository.LatestUserOSSSetting(userID)
	return value, MapError(err)
}

// UserSettingForUser returns one owned user OSS setting row.
func (s *Store) UserSettingForUser(userID, id string) (*model.UserOSSSetting, error) {
	value, err := s.Repository.UserOSSSettingForUser(userID, id)
	return value, MapError(err)
}

// UserSettingHistory returns the user's OSS setting versions.
func (s *Store) UserSettingHistory(userID string) ([]model.UserOSSSetting, error) {
	return s.Repository.UserOSSSettingsForUser(userID)
}
