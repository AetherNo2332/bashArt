package app

import (
	"context"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

func (s *Service) CreateArkVirtualGroup(ctx context.Context, actor *model.User, input ark.ArkGroupInput) (*ark.ArkPortraitGroupView, error) {
	return s.arkService().CreateArkVirtualGroup(ctx, actor, input)
}

func (s *Service) UpdateArkGroup(actor *model.User, id string, input ark.ArkGroupInput) (*ark.ArkPortraitGroupView, error) {
	return s.arkService().UpdateArkGroup(actor, id, input)
}

func (s *Service) DeleteArkGroup(ctx context.Context, actor *model.User, id string) error {
	return s.arkService().DeleteArkGroup(ctx, actor, id)
}

func (s *Service) CreateArkPortraitAsset(ctx context.Context, actor *model.User, groupID string, input ark.ArkAssetUploadInput) (*ark.ArkPortraitAssetView, error) {
	return s.arkService().CreateArkPortraitAsset(ctx, actor, groupID, input)
}

func (s *Service) RefreshArkPortraitAsset(ctx context.Context, actor *model.User, id string) (*ark.ArkPortraitAssetView, error) {
	return s.arkService().RefreshArkPortraitAsset(ctx, actor, id)
}

func (s *Service) DeleteArkPortraitAsset(ctx context.Context, actor *model.User, id string) error {
	return s.arkService().DeleteArkPortraitAsset(ctx, actor, id)
}

func (s *Service) AddArkPortraitAssetToLibrary(actor *model.User, id string) (string, error) {
	return s.arkService().AddArkPortraitAssetToLibrary(actor, id)
}

func (s *Service) PrepareArkPortraitAssetDelivery(actor *model.User, id string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	return s.arkService().PrepareArkPortraitAssetDelivery(actor, id, options, rangeHeader)
}
