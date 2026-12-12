package bootstrap

import (
	"io"
	"mime/multipart"

	"yingce/backend/internal/appearance"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/appearancestore"
)

// Resource access is bound at call time: resource bootstrap also consumes the
// appearance reference reader, so capturing a nil resource method is invalid.
type appearanceMedia struct {
	resolve func() *resource.Service
}

var _ appearance.MediaPort = appearanceMedia{}

func (m appearanceMedia) available() bool { return m.resolve != nil && m.resolve() != nil }
func (m appearanceMedia) UploadResource(id string, h *multipart.FileHeader, kind string, w, hgt int, ms int64, keys ...string) (*model.Resource, error) {
	if !m.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return m.resolve().UploadResource(id, h, kind, w, hgt, ms, keys...)
}
func (m appearanceMedia) UploadLocalResource(id string, h *multipart.FileHeader, kind string, w, hgt int, ms int64, keys ...string) (*model.Resource, error) {
	if !m.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return m.resolve().UploadLocalResource(id, h, kind, w, hgt, ms, keys...)
}
func (m appearanceMedia) OpenResource(id, key string) (*model.Resource, io.ReadCloser, error) {
	if !m.available() {
		return nil, nil, appearance.ErrRuntimeUnavailable
	}
	return m.resolve().OpenResource(id, key)
}
func (m appearanceMedia) OpenStoredResourceRange(id string, r *model.Resource, header string) (*assets.ResourceStream, error) {
	if !m.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return m.resolve().OpenStoredResourceRange(id, r, header)
}
func (m appearanceMedia) PrepareStoredResourceDelivery(id string, r *model.Resource, o assets.AccessOptions, header string) (*assets.ResourceDelivery, error) {
	if !m.available() {
		return nil, appearance.ErrRuntimeUnavailable
	}
	return m.resolve().PrepareStoredResourceDelivery(id, r, o, header)
}

func newAppearanceRuntime(repo *repository.Repository, svc *Host, dataDir string) (*appearance.Service, *appearance.DrawingService, error) {
	if repo == nil || svc == nil {
		return nil, nil, appearance.ErrRuntimeUnavailable
	}
	store := appearancestore.New(repo)
	media := appearanceMedia{resolve: func() *resource.Service { return svc.ResourceService }}
	runtime, err := appearance.New(appearance.Dependencies{Store: store, Media: media, Admin: svc, Locker: svc.ResourceStorageLocker(), DataDir: dataDir})
	if err != nil {
		return nil, nil, err
	}
	drawing, err := appearance.NewDrawing(store, svc)
	if err != nil {
		return nil, nil, err
	}
	return runtime, drawing, nil
}

func adminAppearanceReferences(runtime *appearance.Service, ids []string) []adminstorage.ResourceReferencesGroup {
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
