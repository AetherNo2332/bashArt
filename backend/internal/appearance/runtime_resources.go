package appearance

import (
	"errors"
	"mime/multipart"
	"os"
	"path/filepath"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Service) validateAppearanceReferences(actor *model.User, value AppearanceSetting, before AppearanceSetting) (AppearanceSetting, error) {
	if value.Canvas.Live2DResourceID != "" {
		entry, err := s.validateLive2DResource(actor, value.Canvas.Live2DResourceID, before.Canvas.Live2DResourceID)
		if err != nil {
			return value, err
		}
		value.Canvas.Live2DEntry = entry
	}
	if value.Canvas.AvatarBundleResourceID != "" {
		manifest, err := s.validateAgentAvatarBundleResource(actor, value.Canvas.AvatarBundleResourceID, before.Canvas.AvatarBundleResourceID)
		if err != nil {
			return value, err
		}
		for _, clip := range value.Canvas.AvatarClipStates {
			if _, exists := manifest.Clips[clip]; !exists {
				return value, badRequest("状态映射引用的动画不存在：" + clip)
			}
		}
	}
	if err := s.validateUpdateAnnouncementResources(actor, value.Updates, before.Updates); err != nil {
		return value, err
	}
	for _, candidate := range []struct {
		slot       string
		resourceID string
		currentID  string
	}{
		{slot: AssetLogo, resourceID: value.LogoResourceID, currentID: before.LogoResourceID},
		{slot: AssetDarkLogo, resourceID: value.DarkLogoResourceID, currentID: before.DarkLogoResourceID},
		{slot: AssetVideo, resourceID: value.AuthVideoResourceID, currentID: before.AuthVideoResourceID},
		{slot: AssetPoster, resourceID: value.AuthVideoPosterResourceID, currentID: before.AuthVideoPosterResourceID},
	} {
		if err := s.validateAppearanceResource(actor, candidate.slot, candidate.resourceID, candidate.currentID); err != nil {
			return value, err
		}
	}
	return value, nil
}

func (s *Service) UploadAppearanceAsset(actor *model.User, slot string, header *multipart.FileHeader) (*model.Resource, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	mimeType, err := ValidateUpload(slot, header)
	if err != nil {
		return nil, err
	}
	// UploadResource otherwise trusts a non-empty declared MIME. Replace it with
	// the sniffed value so the persisted resource contract matches the bytes.
	header.Header.Set("Content-Type", mimeType)
	kind := "image"
	if SlotIsVideo(slot) {
		kind = "video"
	}
	var resource *model.Resource
	// Logos are tiny, installation-owned assets. Keep them in the server's
	// persistent resource directory so their availability and cost do not
	// depend on the administrator's currently selected object storage.
	if slot == AssetLogo || slot == AssetDarkLogo {
		resource, err = s.media.UploadLocalResource(actor.ID, header, kind, 0, 0, 0)
	} else {
		resource, err = s.media.UploadResource(actor.ID, header, kind, 0, 0, 0)
	}
	if err != nil {
		return nil, err
	}
	resource.PublicURL = ""
	return resource, nil
}

func (s *Service) OpenAppearanceAsset(slot string, rangeHeader string) (*assets.ResourceStream, error) {
	_, value, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	resourceID := ResourceID(value, slot)
	if resourceID == "" {
		return nil, kernel.NotFound("未配置该外观资源")
	}
	resource, err := s.repo.Resource(resourceID)
	if err != nil {
		if errors.Is(err, ErrRecordNotFound) {
			return nil, kernel.NotFound("外观资源不存在")
		}
		return nil, err
	}
	if err := ValidateResourceType(slot, resource); err != nil {
		return nil, err
	}
	return s.media.OpenStoredResourceRange(resource.UserID, resource, rangeHeader)
}

func (s *Service) PrepareAppearanceAssetDelivery(slot string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	_, value, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	resourceID := ResourceID(value, slot)
	if resourceID == "" {
		return nil, kernel.NotFound("未配置该外观资源")
	}
	resource, err := s.repo.Resource(resourceID)
	if err != nil {
		if errors.Is(err, ErrRecordNotFound) {
			return nil, kernel.NotFound("外观资源不存在")
		}
		return nil, err
	}
	if err := ValidateResourceType(slot, resource); err != nil {
		return nil, err
	}
	if options.Purpose == "" {
		options.Purpose = assets.PurposeDisplay
	}
	return s.media.PrepareStoredResourceDelivery(resource.UserID, resource, options, rangeHeader)
}

func (s *Service) resolveAvailableAppearanceAssets(value AppearanceSetting) AppearanceSetting {
	for _, slot := range AssetSlots() {
		resourceID := ResourceID(value, slot)
		if resourceID == "" || s.appearanceAssetAvailable(slot, resourceID) {
			continue
		}
		ClearResourceSlot(&value, slot)
	}
	if value.Canvas.AvatarBundleResourceID != "" && !s.agentAvatarBundleAvailable(value.Canvas.AvatarBundleResourceID) {
		value.Canvas.AvatarBundleResourceID = ""
	}
	return value
}

func (s *Service) appearanceAssetAvailable(slot string, resourceID string) bool {
	resource, err := s.repo.Resource(resourceID)
	if err != nil || ValidateResourceType(slot, resource) != nil {
		return false
	}
	if resource.Provider != "local" {
		return true
	}
	info, err := os.Stat(filepath.Join(s.dataDir, "resources", filepath.FromSlash(resource.ObjectKey)))
	return err == nil && !info.IsDir()
}

func (s *Service) validateAppearanceResource(actor *model.User, slot string, resourceID string, currentID string) error {
	if resourceID == "" {
		return nil
	}
	resource, err := s.repo.Resource(resourceID)
	if err != nil {
		return badRequest("选择的外观资源不存在")
	}
	if resourceID != currentID && resource.UserID != actor.ID {
		return kernel.Forbidden("只能使用当前管理员上传的外观资源")
	}
	return ValidateResourceType(slot, resource)
}
