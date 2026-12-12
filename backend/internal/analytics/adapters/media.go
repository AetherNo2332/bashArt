// Package adapters binds analytics media reads to the resource owner at call
// time. Analytics is composed before the resource runtime, so no resource
// method value may be captured during construction.
package adapters

import (
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
)

type Media struct{ resolve func() *resource.Service }

var _ analytics.MediaPort = Media{}

// NewMedia returns a media port that resolves the resource service per call.
func NewMedia(resolve func() *resource.Service) Media { return Media{resolve: resolve} }

func (m Media) service() *resource.Service {
	if m.resolve == nil {
		return nil
	}
	return m.resolve()
}

func (m Media) OpenStoredResourceRange(owner string, row *model.Resource, rangeHeader string) (*assets.ResourceStream, error) {
	service := m.service()
	if service == nil {
		return nil, analytics.ErrUnavailable
	}
	return service.OpenStoredResourceRange(owner, row, rangeHeader)
}

func (m Media) PrepareStoredResourceDelivery(owner string, row *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	service := m.service()
	if service == nil {
		return nil, analytics.ErrUnavailable
	}
	return service.PrepareStoredResourceDelivery(owner, row, options, rangeHeader)
}
