// Package adapters binds announcement storage callbacks to explicit resource
// owners. The resource service is resolved per call because announcements are
// composed before the resource runtime.
package adapters

import (
	"errors"
	"mime/multipart"
	"sync"

	"yingce/backend/internal/announcement"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
)

// NewResourceDeps returns the announcement persistence callbacks. resolve and
// locker are owned by the composition root; nil resources fail closed.
func NewResourceDeps(resolve func() *resource.Service, locker sync.Locker) announcement.Deps {
	service := func() *resource.Service {
		if resolve == nil {
			return nil
		}
		return resolve()
	}
	return announcement.Deps{
		LockImages: func() (func(), error) {
			if locker == nil {
				return nil, errors.New("resource lock is required")
			}
			locker.Lock()
			return locker.Unlock, nil
		},
		Upload: func(userID string, header *multipart.FileHeader, kind string) (*model.Resource, error) {
			svc := service()
			if svc == nil {
				return nil, resource.ErrUnavailable
			}
			return svc.UploadResource(userID, header, kind, 0, 0, 0)
		},
		DeleteObject: func(userID string, item *model.Resource) error {
			svc := service()
			if svc == nil {
				return resource.ErrUnavailable
			}
			return svc.DeleteStoredResourceObject(userID, item)
		},
		DeletionJobs: func(item *model.Resource) []model.ResourceDeletionJob {
			if item == nil {
				return nil
			}
			return resource.DeletionJobs(item.UserID, []model.Resource{*item})
		},
		OpenRange: func(userID string, item *model.Resource, rangeHeader string) (*assets.ResourceStream, error) {
			svc := service()
			if svc == nil {
				return nil, resource.ErrUnavailable
			}
			return svc.OpenStoredResourceRange(userID, item, rangeHeader)
		},
		PrepareDelivery: func(userID string, item *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
			svc := service()
			if svc == nil {
				return nil, resource.ErrUnavailable
			}
			return svc.PrepareStoredResourceDelivery(userID, item, options, rangeHeader)
		},
	}
}
