package bootstrap

import (
	"io"
	"log"

	"yingce/backend/internal/assets/resource"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

// resourceOutputAdapter maps canvas output calls onto the injected resource and
// storage owners. Canvas is assembled before those owners exist, so the
// composition root binds them once storage assembly completes.
type resourceOutputAdapter struct {
	resources *resource.Service
	storage   *storage.Application
}

var _ canvasapp.OutputResources = resourceOutputAdapter{}

func (h resourceOutputAdapter) ResourceForUploadKey(user string, key *string) (*model.Resource, error) {
	if h.resources == nil {
		return nil, resource.ErrUnavailable
	}
	return h.resources.ResourceForUploadKey(user, key)
}
func (h resourceOutputAdapter) ReserveGeneratedResourceQuota(user string, size int64) (string, error) {
	if h.storage == nil {
		return "", resource.ErrUnavailable
	}
	return h.storage.ReserveGeneratedResourceQuota(user, size)
}
func (h resourceOutputAdapter) ReleaseUserUploadQuota(user, day string, size int64) {
	if h.storage == nil {
		log.Printf("canvas output quota release: %v", resource.ErrUnavailable)
		return
	}
	h.storage.ReleaseUserUploadQuota(user, day, size)
}
func (h resourceOutputAdapter) CommitUserUploadQuota(user string, size int64) {
	if h.storage == nil {
		log.Printf("canvas output quota commit: %v", resource.ErrUnavailable)
		return
	}
	h.storage.CommitUserUploadQuota(user, size)
}
func (h resourceOutputAdapter) OpenResource(user, id string) (*model.Resource, io.ReadCloser, error) {
	if h.resources == nil {
		return nil, nil, resource.ErrUnavailable
	}
	return h.resources.OpenResource(user, id)
}
func (h resourceOutputAdapter) StoreResourceObject(row *model.Resource, name string, body io.Reader) (string, error) {
	if h.resources == nil {
		return "", resource.ErrUnavailable
	}
	return h.resources.StoreResourceObject(row, name, body)
}
func (h resourceOutputAdapter) StoreResourceWithWriter(req resource.WriteRequest, body io.Reader, writer func(*model.Resource, string, io.Reader) (string, error)) (*model.Resource, bool, error) {
	if h.resources == nil {
		return nil, false, resource.ErrUnavailable
	}
	return h.resources.StoreResourceWithWriter(req, body, writer)
}
