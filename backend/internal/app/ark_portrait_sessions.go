package app

import (
	"context"
	"net/url"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/model"
)

func (s *Service) CreateArkPortraitSession(ctx context.Context, actor *model.User, name, lang string) (*ark.ArkPortraitSessionView, error) {
	return s.arkService().CreateArkPortraitSession(ctx, actor, name, lang)
}

func (s *Service) HandleArkPortraitCallback(ctx context.Context, state string, query url.Values) string {
	return s.arkService().HandleArkPortraitCallback(ctx, state, query)
}

func (s *Service) ArkPortraitSessionStatus(actor *model.User, id string) (*ark.ArkPortraitSessionView, error) {
	return s.arkService().ArkPortraitSessionStatus(actor, id)
}

func (s *Service) CheckArkPortraitSession(ctx context.Context, actor *model.User, id string) (*ark.ArkPortraitSessionView, error) {
	return s.arkService().CheckArkPortraitSession(ctx, actor, id)
}

func (s *Service) CancelArkPortraitSession(actor *model.User, id string) (*ark.ArkPortraitSessionView, error) {
	return s.arkService().CancelArkPortraitSession(actor, id)
}
