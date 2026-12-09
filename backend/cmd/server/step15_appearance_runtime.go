package main

import (
	"errors"
	"gorm.io/gorm"
	"io"
	"mime/multipart"
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type step15AppearanceStore struct{ *repository.Repository }

var _ appearance.Store = step15AppearanceStore{}

func (s step15AppearanceStore) SystemSetting(key string) (*model.SystemSetting, error) {
	value, err := s.Repository.SystemSetting(key)
	return value, step15AppearanceError(err)
}
func (s step15AppearanceStore) Resource(id string) (*model.Resource, error) {
	value, err := s.Repository.Resource(id)
	return value, step15AppearanceError(err)
}

type step15AppearanceMappedError struct{ cause error }

func (e step15AppearanceMappedError) Error() string { return e.cause.Error() }
func (e step15AppearanceMappedError) Unwrap() error { return e.cause }
func (e step15AppearanceMappedError) Is(target error) bool {
	return target == appearance.ErrRecordNotFound
}
func step15AppearanceError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return step15AppearanceMappedError{cause: err}
	}
	return err
}

// Resource access is bound at call time: resource bootstrap also consumes the
// appearance reference reader, so capturing a nil resource method is invalid.
type step15AppearanceMedia struct{ svc *service.Service }

var _ appearance.MediaPort = step15AppearanceMedia{}

func (m step15AppearanceMedia) available() bool { return m.svc != nil && m.svc.ResourceService != nil }
func (m step15AppearanceMedia) UploadResource(id string, h *multipart.FileHeader, kind string, w, hgt int, ms int64, keys ...string) (*model.Resource, error) {
	if !m.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return m.svc.ResourceService.UploadResource(id, h, kind, w, hgt, ms, keys...)
}
func (m step15AppearanceMedia) UploadLocalResource(id string, h *multipart.FileHeader, kind string, w, hgt int, ms int64, keys ...string) (*model.Resource, error) {
	if !m.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return m.svc.ResourceService.UploadLocalResource(id, h, kind, w, hgt, ms, keys...)
}
func (m step15AppearanceMedia) OpenResource(id, key string) (*model.Resource, io.ReadCloser, error) {
	if !m.available() {
		return nil, nil, appearance.ErrRuntimeUnavailable
	}
	return m.svc.ResourceService.OpenResource(id, key)
}
func (m step15AppearanceMedia) OpenStoredResourceRange(id string, r *model.Resource, header string) (*assets.ResourceStream, error) {
	if !m.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return m.svc.ResourceService.OpenStoredResourceRange(id, r, header)
}
func (m step15AppearanceMedia) PrepareStoredResourceDelivery(id string, r *model.Resource, o assets.AccessOptions, header string) (*assets.ResourceDelivery, error) {
	if !m.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return m.svc.ResourceService.PrepareStoredResourceDelivery(id, r, o, header)
}

func newStep15AppearanceRuntime(repo *repository.Repository, svc *service.Service, dataDir string) (*appearance.Service, *appearance.DrawingService, error) {
	if repo == nil || svc == nil {
		return nil, nil, appearance.ErrRuntimeUnavailable
	}
	store := step15AppearanceStore{Repository: repo}
	runtime, err := appearance.New(appearance.Dependencies{Store: store, Media: step15AppearanceMedia{svc: svc}, Admin: svc, Locker: svc.ResourceStorageLocker(), DataDir: dataDir})
	if err != nil {
		return nil, nil, err
	}
	drawing, err := appearance.NewDrawing(store, svc)
	if err != nil {
		return nil, nil, err
	}
	return runtime, drawing, nil
}

func step15AdminAppearanceReferences(runtime *appearance.Service, ids []string) []adminstorage.ResourceReferencesGroup {
	groups := runtime.ResourceReferenceGroups(ids)
	result := make([]adminstorage.ResourceReferencesGroup, 0, len(groups))
	for _, group := range groups {
		items := make([]adminstorage.AdminResourceReferenceView, 0, len(group.References))
		for _, ref := range group.References {
			items = append(items, adminstorage.AdminResourceReferenceView{Kind: ref.Kind, ID: ref.ID, Title: ref.Title})
		}
		result = append(result, adminstorage.ResourceReferencesGroup{ResourceID: group.ResourceID, References: items})
	}
	return result
}
