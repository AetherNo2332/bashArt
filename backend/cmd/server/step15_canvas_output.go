package main

import (
	"io"
	"log"
	"yingce/backend/internal/assets/resource"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// Resolve the already injected owner at call time: canvas is constructed before
// resource, whose delete callback itself requires the injected canvas instance.
type resourceOutputAdapter struct{ svc *service.Service }

var _ canvasapp.OutputResources = resourceOutputAdapter{}

func (h resourceOutputAdapter) ResourceForUploadKey(user string, key *string) (*model.Resource, error) {
	if h.svc == nil || h.svc.ResourceService == nil {
		return nil, resource.ErrUnavailable
	}
	return h.svc.ResourceService.ResourceForUploadKey(user, key)
}
func (h resourceOutputAdapter) ReserveGeneratedResourceQuota(user string, size int64) (string, error) {
	if h.svc == nil || h.svc.StorageApplication == nil {
		return "", resource.ErrUnavailable
	}
	return h.svc.StorageApplication.ReserveGeneratedResourceQuota(user, size)
}
func (h resourceOutputAdapter) ReleaseUserUploadQuota(user, day string, size int64) {
	if h.svc == nil || h.svc.StorageApplication == nil {
		log.Printf("canvas output quota release: %v", resource.ErrUnavailable)
		return
	}
	h.svc.StorageApplication.ReleaseUserUploadQuota(user, day, size)
}
func (h resourceOutputAdapter) CommitUserUploadQuota(user string, size int64) {
	if h.svc == nil || h.svc.StorageApplication == nil {
		log.Printf("canvas output quota commit: %v", resource.ErrUnavailable)
		return
	}
	h.svc.StorageApplication.CommitUserUploadQuota(user, size)
}
func (h resourceOutputAdapter) OpenResource(user, id string) (*model.Resource, io.ReadCloser, error) {
	if h.svc == nil || h.svc.ResourceService == nil {
		return nil, nil, resource.ErrUnavailable
	}
	return h.svc.ResourceService.OpenResource(user, id)
}
func (h resourceOutputAdapter) StoreResourceObject(row *model.Resource, name string, body io.Reader) (string, error) {
	if h.svc == nil || h.svc.ResourceService == nil {
		return "", resource.ErrUnavailable
	}
	return h.svc.ResourceService.StoreResourceObject(row, name, body)
}
func (h resourceOutputAdapter) StoreResourceWithWriter(req resource.WriteRequest, body io.Reader, writer func(*model.Resource, string, io.Reader) (string, error)) (*model.Resource, bool, error) {
	if h.svc == nil || h.svc.ResourceService == nil {
		return nil, false, resource.ErrUnavailable
	}
	return h.svc.ResourceService.StoreResourceWithWriter(req, body, writer)
}
