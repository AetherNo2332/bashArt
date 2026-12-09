package app

import (
	"encoding/json"
	"errors"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"yingce/backend/internal/assets/adminstorage"

	"yingce/backend/internal/appearance"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

const appearanceSettingKey = "appearance"

const (
	AppearanceAssetLogo        = appearance.AssetLogo
	AppearanceAssetDarkLogo    = appearance.AssetDarkLogo
	AppearanceAssetVideo       = appearance.AssetVideo
	AppearanceAssetPoster      = appearance.AssetPoster
	AppearanceAssetUpdateImage = appearance.AssetUpdateImage
	AppearanceAssetUpdateVideo = appearance.AssetUpdateVideo
)

const (
	appearanceSchemaVersion    = appearance.SchemaVersion
	defaultAppearanceBrandName = appearance.DefaultBrandName
	defaultAppearanceBrandSlug = appearance.DefaultBrandSlug
	defaultAppearanceSkinID    = appearance.DefaultSkinID
	defaultAppearanceLogoURL   = appearance.DefaultLogoURL
	defaultAppearanceVideoURL  = appearance.DefaultVideoURL
	defaultAppearancePosterURL = appearance.DefaultPosterURL
	defaultAppearanceHeroTitle = appearance.DefaultHeroTitle
	defaultRedeemPurchaseURL   = appearance.DefaultRedeemPurchaseURL
)

type AppearanceSetting = appearance.AppearanceSetting
type PublicAppearanceSetting = appearance.PublicAppearanceSetting
type AdminAppearanceSetting = appearance.AdminAppearanceSetting

func defaultAppearanceSetting() AppearanceSetting {
	return appearance.DefaultSetting()
}

func AppearanceAssetMaxBytes(slot string) (int64, error) {
	return appearance.AssetMaxBytes(slot)
}

func (s *Service) Appearance() (*PublicAppearanceSetting, error) {
	setting, value, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	value = s.resolveAvailableAppearanceAssets(value)
	return appearance.PublicSetting(setting, value), nil
}

func (s *Service) AdminAppearance(actor *model.User) (*AdminAppearanceSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	setting, value, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	value = s.resolveAvailableAppearanceAssets(value)
	result := &AdminAppearanceSetting{
		AppearanceSetting: value,
		Public:            *appearance.PublicSetting(setting, value),
		Configured:        setting != nil,
	}
	if setting != nil {
		result.UpdatedBy = setting.UpdatedBy
		result.CreatedAt = setting.CreatedAt
		result.UpdatedAt = setting.UpdatedAt
	}
	return result, nil
}

func (s *Service) UpdateAppearance(actor *model.User, value AppearanceSetting) (*AdminAppearanceSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	value, err := appearance.NormalizeSetting(value)
	if err != nil {
		return nil, err
	}

	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	current, before, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	value, err = s.validateAppearanceReferences(actor, value, before)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	setting := model.SystemSetting{Key: appearanceSettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}
	if current != nil {
		setting.CreatedAt = current.CreatedAt
	}
	if err := s.repo.SaveSystemSetting(&setting); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "appearance.update", "system_setting", appearanceSettingKey, "更新外观配置", map[string]any{"before": before, "after": value}); err != nil {
		return nil, err
	}
	return s.AdminAppearance(actor)
}

// validateAppearanceReferences 校验 Live2D、动画包、公告媒体和外观资源的归属与就绪状态，
// 并回填 Live2DEntry 等由服务端解析的字段。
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
				return value, BadAuthRequest("状态映射引用的动画不存在：" + clip)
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
		{slot: AppearanceAssetLogo, resourceID: value.LogoResourceID, currentID: before.LogoResourceID},
		{slot: AppearanceAssetDarkLogo, resourceID: value.DarkLogoResourceID, currentID: before.DarkLogoResourceID},
		{slot: AppearanceAssetVideo, resourceID: value.AuthVideoResourceID, currentID: before.AuthVideoResourceID},
		{slot: AppearanceAssetPoster, resourceID: value.AuthVideoPosterResourceID, currentID: before.AuthVideoPosterResourceID},
	} {
		if err := s.validateAppearanceResource(actor, candidate.slot, candidate.resourceID, candidate.currentID); err != nil {
			return value, err
		}
	}
	return value, nil
}

func (s *Service) ResetAppearance(actor *model.User) (*AdminAppearanceSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}

	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	_, before, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	if err := s.repo.DeleteSystemSetting(appearanceSettingKey); err != nil {
		return nil, err
	}
	after := defaultAppearanceSetting()
	if err := s.appendAdminAudit(actor, "appearance.reset", "system_setting", appearanceSettingKey, "恢复影策默认品牌标识", map[string]any{"before": before, "after": after}); err != nil {
		return nil, err
	}
	return s.AdminAppearance(actor)
}

func (s *Service) UploadAppearanceAsset(actor *model.User, slot string, header *multipart.FileHeader) (*model.Resource, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	mimeType, err := appearance.ValidateUpload(slot, header)
	if err != nil {
		return nil, err
	}
	// UploadResource otherwise trusts a non-empty declared MIME. Replace it with
	// the sniffed value so the persisted resource contract matches the bytes.
	header.Header.Set("Content-Type", mimeType)
	kind := "image"
	if appearance.SlotIsVideo(slot) {
		kind = "video"
	}
	var resource *model.Resource
	// Logos are tiny, installation-owned assets. Keep them in the server's
	// persistent resource directory so their availability and cost do not
	// depend on the administrator's currently selected object storage.
	if slot == AppearanceAssetLogo || slot == AppearanceAssetDarkLogo {
		resource, err = s.UploadLocalResource(actor.ID, header, kind, 0, 0, 0)
	} else {
		resource, err = s.UploadResource(actor.ID, header, kind, 0, 0, 0)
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
	resourceID := appearance.ResourceID(value, slot)
	if resourceID == "" {
		return nil, NotFound("未配置该外观资源")
	}
	resource, err := s.repo.Resource(resourceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NotFound("外观资源不存在")
		}
		return nil, err
	}
	if err := appearance.ValidateResourceType(slot, resource); err != nil {
		return nil, err
	}
	return s.OpenStoredResourceRange(resource.UserID, resource, rangeHeader)
}

func (s *Service) PrepareAppearanceAssetDelivery(slot string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	_, value, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	resourceID := appearance.ResourceID(value, slot)
	if resourceID == "" {
		return nil, NotFound("未配置该外观资源")
	}
	resource, err := s.repo.Resource(resourceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NotFound("外观资源不存在")
		}
		return nil, err
	}
	if err := appearance.ValidateResourceType(slot, resource); err != nil {
		return nil, err
	}
	if options.Purpose == "" {
		options.Purpose = assets.PurposeDisplay
	}
	return s.PrepareStoredResourceDelivery(resource.UserID, resource, options, rangeHeader)
}

func (s *Service) appearanceResourceReferences(resourceIDs []string) map[string][]adminstorage.AdminResourceReferenceView {
	result := make(map[string][]adminstorage.AdminResourceReferenceView)
	_, value, err := s.readAppearance()
	if err != nil {
		// Invalid appearance JSON must fail closed for deletion. The caller turns
		// this sentinel into a visible blocked reference instead of deleting files.
		for _, resourceID := range resourceIDs {
			result[resourceID] = []adminstorage.AdminResourceReferenceView{{Kind: "外观", ID: appearanceSettingKey, Title: "外观配置无法读取"}}
		}
		return result
	}
	candidates := []struct {
		resourceID string
		title      string
	}{
		{resourceID: value.LogoResourceID, title: "浅色模式品牌 Logo"},
		{resourceID: value.DarkLogoResourceID, title: "深色模式品牌 Logo"},
		{resourceID: value.AuthVideoResourceID, title: "登录页品牌视频"},
		{resourceID: value.AuthVideoPosterResourceID, title: "登录页视频封面"},
		{resourceID: value.Canvas.Live2DResourceID, title: "画布 Agent Live2D 形象"},
		{resourceID: value.Canvas.AvatarBundleResourceID, title: "画布 Agent 动画包"},
	}
	for _, release := range value.Updates.Releases {
		for _, block := range release.Blocks {
			if block.ResourceID != "" {
				candidates = append(candidates, struct {
					resourceID string
					title      string
				}{block.ResourceID, "更新公告 " + release.Version})
			}
		}
	}
	wanted := make(map[string]struct{}, len(resourceIDs))
	for _, resourceID := range resourceIDs {
		wanted[resourceID] = struct{}{}
	}
	for _, candidate := range candidates {
		if candidate.resourceID == "" {
			continue
		}
		if _, exists := wanted[candidate.resourceID]; exists {
			result[candidate.resourceID] = adminstorage.AppendUniqueReference(result[candidate.resourceID], adminstorage.AdminResourceReferenceView{Kind: "外观", ID: appearanceSettingKey, Title: candidate.title})
		}
	}
	return result
}

func (s *Service) readAppearance() (*model.SystemSetting, AppearanceSetting, error) {
	setting, err := s.repo.SystemSetting(appearanceSettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, defaultAppearanceSetting(), nil
	}
	if err != nil {
		return nil, AppearanceSetting{}, err
	}
	value := defaultAppearanceSetting()
	// Decode stored themes without reusing built-in slice entries: omitted
	// fields must be migrated according to each stored theme's identity.
	value.SkinThemes = nil
	if strings.TrimSpace(setting.ValueJSON) == "" || json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return nil, AppearanceSetting{}, errors.New("外观配置格式无效")
	}
	return setting, appearance.NormalizeStoredSetting(value), nil
}

// resolveAvailableAppearanceAssets prevents stale resource references from
// being advertised to anonymous clients or echoed back into the admin editor.
// Remote objects are not probed on every appearance request; the frontend has
// its own load-error fallback for objects that disappear outside the system.
func (s *Service) resolveAvailableAppearanceAssets(value AppearanceSetting) AppearanceSetting {
	for _, slot := range appearance.AssetSlots() {
		resourceID := appearance.ResourceID(value, slot)
		if resourceID == "" || s.appearanceAssetAvailable(slot, resourceID) {
			continue
		}
		appearance.ClearResourceSlot(&value, slot)
	}
	if value.Canvas.AvatarBundleResourceID != "" && !s.agentAvatarBundleAvailable(value.Canvas.AvatarBundleResourceID) {
		value.Canvas.AvatarBundleResourceID = ""
	}
	return value
}

func (s *Service) appearanceAssetAvailable(slot string, resourceID string) bool {
	resource, err := s.repo.Resource(resourceID)
	if err != nil || appearance.ValidateResourceType(slot, resource) != nil {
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
		return BadAuthRequest("选择的外观资源不存在")
	}
	if resourceID != currentID && resource.UserID != actor.ID {
		return Forbidden("只能使用当前管理员上传的外观资源")
	}
	return appearance.ValidateResourceType(slot, resource)
}

func validateAppearanceUpload(slot string, header *multipart.FileHeader) (string, error) {
	return appearance.ValidateUpload(slot, header)
}

func (s *Service) appearanceBrandName() string {
	brandName, _ := s.appearanceIdentity()
	return brandName
}

func (s *Service) appearanceIdentity() (string, string) {
	_, value, err := s.readAppearance()
	if err != nil || strings.TrimSpace(value.BrandName) == "" {
		return defaultAppearanceBrandName, defaultAppearanceBrandSlug
	}
	return value.BrandName, value.BrandSlug
}

type CanvasAppearance = appearance.CanvasAppearance

func defaultCanvasAppearance() CanvasAppearance {
	return appearance.DefaultCanvasAppearance()
}

func normalizeCanvasAppearance(value CanvasAppearance) (CanvasAppearance, error) {
	return appearance.NormalizeCanvasAppearance(value)
}

func validAvatarState(state string) bool {
	return appearance.ValidAvatarState(state)
}

func validAvatarClipID(value string) bool {
	return appearance.ValidAvatarClipID(value)
}

type AppearanceSkinModeTokens = appearance.AppearanceSkinModeTokens
type AppearanceSkinComponentTokens = appearance.AppearanceSkinComponentTokens
type AppearanceSkinTokens = appearance.AppearanceSkinTokens
type AppearanceSkinButtons = appearance.AppearanceSkinButtons
type AppearanceSkinButtonFill = appearance.AppearanceSkinButtonFill
type AppearanceSkinTheme = appearance.AppearanceSkinTheme

func defaultAppearanceSkinButtons() AppearanceSkinButtons {
	return appearance.DefaultAppearanceSkinButtons()
}

func defaultAppearanceSkinThemes() []AppearanceSkinTheme {
	return appearance.DefaultAppearanceSkinThemes()
}

func defaultClassicAppearanceSkin() AppearanceSkinTheme {
	return appearance.DefaultClassicAppearanceSkin()
}

func cloneAppearanceSkin(source AppearanceSkinTheme, id, name, description string) AppearanceSkinTheme {
	return appearance.CloneAppearanceSkin(source, id, name, description)
}

func normalizeAppearanceSkinThemes(themes []AppearanceSkinTheme) []AppearanceSkinTheme {
	return appearance.NormalizeAppearanceSkinThemes(themes)
}

func validateAppearanceSkinThemes(themes []AppearanceSkinTheme, selectedID string) error {
	return appearance.ValidateAppearanceSkinThemes(themes, selectedID)
}

func activeAppearanceSkin(themes []AppearanceSkinTheme, id string) AppearanceSkinTheme {
	return appearance.ActiveAppearanceSkin(themes, id)
}

// DiagnosticBrandIdentity retains the configured display fallback for diagnostic exports.
func (s *Service) DiagnosticBrandIdentity() (string, string) {
	if s == nil {
		return defaultAppearanceBrandName, defaultAppearanceBrandSlug
	}
	return s.appearanceIdentity()
}

func (s *Service) ResourceAppearanceReferences(ids []string) []string {
	refs := s.appearanceResourceReferences(ids)
	result := make([]string, 0, len(refs))
	for id := range refs {
		result = append(result, id)
	}
	return result
}

func (s *Service) AdminAppearanceResourceReferences(ids []string) []adminstorage.ResourceReferencesGroup {
	refs := s.appearanceResourceReferences(ids)
	result := make([]adminstorage.ResourceReferencesGroup, 0, len(refs))
	for id, items := range refs {
		result = append(result, adminstorage.ResourceReferencesGroup{ResourceID: id, References: items})
	}
	return result
}
