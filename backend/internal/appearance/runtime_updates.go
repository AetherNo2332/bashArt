package appearance

import (
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Service) validateUpdateAnnouncementResources(actor *model.User, value, before UpdateAnnouncement) error {
	for _, release := range value.Releases {
		for _, block := range release.Blocks {
			if block.ResourceID == "" {
				continue
			}
			current := ""
			if UpdateReferenced(before, block.ResourceID) {
				current = block.ResourceID
			}
			slot := UpdateResourceSlot(block.Type)
			if err := s.validateAppearanceResource(actor, slot, block.ResourceID, current); err != nil {
				return err
			}
			resource, err := s.repo.Resource(block.ResourceID)
			if err != nil {
				return err
			}
			maxBytes, _ := AssetMaxBytes(slot)
			if resource.Size <= 0 || resource.Size > maxBytes {
				return badRequest("公告媒体大小超过允许范围")
			}
		}
	}
	return nil
}

func (s *Service) PrepareUpdateAnnouncementDelivery(actor *model.User, id string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if actor != nil {
		if err := s.requireAdmin(actor); err != nil {
			return nil, err
		}
	}
	_, value, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	referenced := UpdateReferenced(value.Updates, id)
	if actor == nil && (!value.Updates.Enabled || !referenced) {
		return nil, kernel.NotFound("公告媒体未发布")
	}
	resource, err := s.repo.Resource(id)
	if err != nil {
		return nil, kernel.NotFound("公告媒体不存在")
	}
	if actor != nil && resource.UserID != actor.ID && !referenced {
		return nil, kernel.Forbidden("不能预览其他管理员的未发布媒体")
	}
	if resource.Kind != "image" && resource.Kind != "video" {
		return nil, badRequest("公告仅支持图片和视频")
	}
	if err := ValidateResourceType(UpdateResourceSlot(resource.Kind), resource); err != nil {
		return nil, err
	}
	if options.Purpose == "" {
		options.Purpose = assets.PurposeDisplay
	}
	return s.media.PrepareStoredResourceDelivery(resource.UserID, resource, options, rangeHeader)
}
