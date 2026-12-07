package app

import (
	"context"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/model"
)

func (s *Service) AdminArkGroups(actor *model.User, query ark.AdminArkGroupQuery) (*ark.AdminArkGroupPage, error) {
	return s.arkService().AdminArkGroups(actor, query)
}

func (s *Service) AdminArkGroup(actor *model.User, id string) (*ark.ArkPortraitGroupView, error) {
	return s.arkService().AdminArkGroup(actor, id)
}

func (s *Service) AdminCreateArkGroup(ctx context.Context, actor *model.User, req ark.AdminArkGroupCreateRequest) (*ark.ArkPortraitGroupView, error) {
	return s.arkService().AdminCreateArkGroup(ctx, actor, req)
}

func (s *Service) AdminCreateArkPortraitSession(ctx context.Context, actor *model.User, name, description, lang string) (*ark.ArkPortraitSessionView, error) {
	return s.arkService().AdminCreateArkPortraitSession(ctx, actor, name, description, lang)
}

func (s *Service) AdminUpdateArkGroup(actor *model.User, id string, req ark.AdminArkGroupUpdateRequest) (*ark.ArkPortraitGroupView, error) {
	return s.arkService().AdminUpdateArkGroup(actor, id, req)
}

func (s *Service) AdminDeleteArkGroup(ctx context.Context, actor *model.User, id string) error {
	return s.arkService().AdminDeleteArkGroup(ctx, actor, id)
}

func (s *Service) AdminCreateArkPortraitAsset(ctx context.Context, actor *model.User, groupID string, input ark.ArkAssetUploadInput) (*ark.ArkPortraitAssetView, error) {
	return s.arkService().AdminCreateArkPortraitAsset(ctx, actor, groupID, input)
}

func (s *Service) AdminDeleteArkPortraitAsset(ctx context.Context, actor *model.User, id string) error {
	return s.arkService().AdminDeleteArkPortraitAsset(ctx, actor, id)
}
