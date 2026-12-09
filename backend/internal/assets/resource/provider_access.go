package resource

import (
	"errors"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

func (s *Service) ResourceForUser(actor *model.User, id string) (*model.Resource, error) {
	if actor == nil || actor.ID == "" {
		return nil, errors.New("用户身份无效")
	}
	if err := s.available(); err != nil {
		return nil, err
	}
	return s.repo.ResourceForUser(actor.ID, id)
}
func (s *Service) ProviderResourceURL(row *model.Resource, expires time.Time) (string, error) {
	if err := s.available(); err != nil {
		return "", err
	}
	access, err := s.ResolveResourceAccess(row, assets.AccessOptions{Purpose: assets.PurposeProvider, ExpiresAt: expires})
	if err != nil {
		return "", err
	}
	return access.URL, nil
}
