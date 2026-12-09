package app

import (
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

type UpdateAnnouncement = appearance.UpdateAnnouncement
type UpdateRelease = appearance.UpdateRelease
type UpdateBlock = appearance.UpdateBlock

func normalizeUpdateAnnouncement(value UpdateAnnouncement) (UpdateAnnouncement, error) {
	return appearance.NormalizeUpdateAnnouncement(value)
}

func updateResourceSlot(kind string) string {
	return appearance.UpdateResourceSlot(kind)
}

func updateReferenced(value UpdateAnnouncement, id string) bool {
	return appearance.UpdateReferenced(value, id)
}

func (s *Service) validateUpdateAnnouncementResources(actor *model.User, value, before UpdateAnnouncement) error {
	for _, release := range value.Releases {
		for _, block := range release.Blocks {
			if block.ResourceID == "" {
				continue
			}
			current := ""
			if updateReferenced(before, block.ResourceID) {
				current = block.ResourceID
			}
			slot := updateResourceSlot(block.Type)
			if err := s.validateAppearanceResource(actor, slot, block.ResourceID, current); err != nil {
				return err
			}
			resource, err := s.repo.Resource(block.ResourceID)
			if err != nil {
				return err
			}
			maxBytes, _ := AppearanceAssetMaxBytes(slot)
			if resource.Size <= 0 || resource.Size > maxBytes {
				return BadAuthRequest("公告媒体大小超过允许范围")
			}
		}
	}
	return nil
}

func publicUpdateAnnouncement(value UpdateAnnouncement, revision string) UpdateAnnouncement {
	return appearance.PublicUpdateAnnouncement(value, revision)
}

// Public delivery is limited to the currently enabled announcement references.
// Draft previews require an administrator and never expose unrelated resources.
func (s *Service) PrepareUpdateAnnouncementDelivery(actor *model.User, id string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if actor != nil {
		if err := s.RequireAdmin(actor); err != nil {
			return nil, err
		}
	}
	_, value, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	referenced := updateReferenced(value.Updates, id)
	if actor == nil && (!value.Updates.Enabled || !referenced) {
		return nil, NotFound("公告媒体未发布")
	}
	resource, err := s.repo.Resource(id)
	if err != nil {
		return nil, NotFound("公告媒体不存在")
	}
	if actor != nil && resource.UserID != actor.ID && !referenced {
		return nil, Forbidden("不能预览其他管理员的未发布媒体")
	}
	if resource.Kind != "image" && resource.Kind != "video" {
		return nil, BadAuthRequest("公告仅支持图片和视频")
	}
	if err := appearance.ValidateResourceType(updateResourceSlot(resource.Kind), resource); err != nil {
		return nil, err
	}
	if options.Purpose == "" {
		options.Purpose = assets.PurposeDisplay
	}
	return s.PrepareStoredResourceDelivery(resource.UserID, resource, options, rangeHeader)
}
