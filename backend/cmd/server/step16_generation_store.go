package main

import (
	"errors"
	"gorm.io/gorm"
	"io"
	"strings"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type step16GenerationStore struct{ svc *service.Service }

func (s step16GenerationStore) SystemChannel(id string) (*model.ModelChannel, error) {
	return s.svc.SystemChannel(id)
}
func (s step16GenerationStore) ChannelModelByKey(id, key string) (*model.ChannelModel, error) {
	return s.svc.HostRepository().ChannelModelByKey(id, key)
}
func (s step16GenerationStore) ChannelModels(id string, all bool) ([]model.ChannelModel, error) {
	return s.svc.HostRepository().ChannelModels(id, all)
}
func (s step16GenerationStore) ChannelMediaTransport(id string) (*generation.ReferenceMediaTransport, error) {
	return channeladmin.New(s.svc.HostRepository(), channeladmin.Deps{}).ChannelMediaTransport(id)
}
func (s step16GenerationStore) OpenResource(user, id string) (*model.Resource, io.ReadCloser, error) {
	return s.svc.OpenResource(user, id)
}
func (s step16GenerationStore) ProviderResourceURL(resource *model.Resource, expires time.Time) (string, error) {
	return s.svc.ProviderResourceURL(resource, expires)
}
func (s step16GenerationStore) ResourceUploadLimitMB() (int64, error) {
	p, err := s.svc.Platform().RuntimePolicy()
	return p.Resource.ResourceUploadMB, err
}
func (s step16GenerationStore) TaskProjectStyleProfile(userID string, canvasOrProjectID string) (string, string, bool, error) {
	id := strings.TrimSpace(canvasOrProjectID)
	if id == "" {
		return "", "", false, nil
	}
	if canvas, err := s.svc.HostRepository().CanvasProjectForUser(userID, id); err == nil {
		if strings.TrimSpace(canvas.ProjectID) == "" {
			return "", "", false, nil
		}
		project, projectErr := s.svc.HostRepository().ProjectForUser(userID, canvas.ProjectID)
		if projectErr != nil {
			return "", "", true, projectErr
		}
		return project.StyleProfileJSON, project.StylePresetID, true, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", false, err
	}
	project, err := s.svc.HostRepository().ProjectForUser(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", false, nil
		}
		return "", "", false, err
	}
	return project.StyleProfileJSON, project.StylePresetID, true, nil
}
