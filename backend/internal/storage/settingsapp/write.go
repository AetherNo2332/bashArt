package settingsapp

import (
	"encoding/json"
	"fmt"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

func (s *Service) AdminOSSSetting(actor *model.User) (*PublicOSSSetting, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	setting, value, err := s.LoadPlatformSetting()
	if err != nil {
		return nil, err
	}
	public, err := s.publicOSSSetting(setting, value, "platform", "")
	if err != nil {
		return nil, err
	}
	return &public, nil
}

func (s *Service) UpdateOSSSetting(actor *model.User, req OSSSettingRequest) (*PublicOSSSetting, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	currentSetting, currentValue, err := s.LoadPlatformSetting()
	if err != nil {
		return nil, err
	}
	next, err := s.preparePlatformSetting(req, currentValue)
	if err != nil {
		return nil, err
	}
	setting, err := s.savePlatformSetting(actor.ID, currentSetting, next)
	if err != nil {
		return nil, err
	}
	if err := s.activateLocation("platform", "", next, currentValue); err != nil {
		return nil, err
	}
	public, err := s.publicOSSSetting(setting, next, "platform", "")
	if err != nil {
		return nil, err
	}
	return &public, nil
}

func (s *Service) UserOSSSetting(actor *model.User) (*PublicOSSSetting, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	setting, value, err := s.LoadUserSetting(actor.ID)
	if err != nil {
		return nil, err
	}
	_, platform, err := s.LoadPlatformSetting()
	if err != nil {
		return nil, err
	}
	public, err := s.publicUserOSSSetting(setting, value, actor.ID, platform.AllowUserS3)
	if err != nil {
		return nil, err
	}
	return &public, nil
}

func (s *Service) UpdateUserOSSSetting(actor *model.User, req OSSSettingRequest) (*PublicOSSSetting, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	_, currentValue, err := s.LoadUserSetting(actor.ID)
	if err != nil {
		return nil, err
	}
	next, err := SettingFromRequest(req, currentValue)
	if err != nil {
		return nil, err
	}
	_, platform, err := s.LoadPlatformSetting()
	if err != nil {
		return nil, err
	}
	next, err = s.prepareUserLocation(actor.ID, next, currentValue, platform.AllowUserS3)
	if err != nil {
		return nil, err
	}
	setting, err := s.appendUserSetting(actor.ID, next)
	if err != nil {
		return nil, err
	}
	if err := s.activateLocation("user", actor.ID, next, currentValue); err != nil {
		return nil, err
	}
	public, err := s.publicUserOSSSetting(setting, next, actor.ID, platform.AllowUserS3)
	if err != nil {
		return nil, err
	}
	return &public, nil
}

// Platform-local delivery requires a validated public server address. Provider
// credential archival and tested-location resolution follow that validation.
func (s *Service) preparePlatformSetting(req OSSSettingRequest, current storage.Settings) (storage.Settings, error) {
	next, err := SettingFromRequest(req, current)
	if err != nil {
		return next, err
	}
	if !next.Enabled {
		if next.PublicBaseURL == "" {
			return next, kernel.BadAuthRequest("服务器本地存储需要填写服务器访问地址")
		}
		if _, err := assets.ValidatePublicResourceBaseURL(next.PublicBaseURL); err != nil {
			return next, fmt.Errorf("服务器访问地址无效：%w", err)
		}
	}
	next = archiveOSSProviderCredentials(next, current)
	return s.resolveLocation("platform", "", next, current)
}

func (s *Service) prepareUserLocation(owner string, next, current storage.Settings, allowUserS3 bool) (storage.Settings, error) {
	if next.Enabled && next.Provider == s3Provider && !allowUserS3 {
		return next, kernel.Forbidden("平台管理员尚未允许个人 S3 兼容存储")
	}
	return s.resolveLocation("user", owner, next, current)
}

func (s *Service) encodeStoredSetting(next storage.Settings) (string, error) {
	stored, err := s.EncryptStorageSetting(next)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(stored)
	return string(raw), err
}

func (s *Service) savePlatformSetting(actorID string, current *model.SystemSetting, next storage.Settings) (*model.SystemSetting, error) {
	encoded, err := s.encodeStoredSetting(next)
	if err != nil {
		return nil, err
	}
	setting := &model.SystemSetting{Key: ossSettingKey, ValueJSON: encoded, UpdatedBy: actorID}
	if current != nil {
		setting.CreatedAt = current.CreatedAt
	}
	if err := s.store.SaveSystemSetting(setting); err != nil {
		return nil, err
	}
	return setting, nil
}

// User settings append versions; resources retain their original version ID.
func (s *Service) appendUserSetting(owner string, next storage.Settings) (*model.UserOSSSetting, error) {
	encoded, err := s.encodeStoredSetting(next)
	if err != nil {
		return nil, err
	}
	setting := &model.UserOSSSetting{ID: s.deps.NewID(), UserID: owner, Enabled: next.Enabled, ValueJSON: encoded}
	if err := s.store.CreateUserOSSSetting(setting); err != nil {
		return nil, err
	}
	return setting, nil
}

func (s *Service) resolveLocation(scope, owner string, next, current storage.Settings) (storage.Settings, error) {
	if next.Provider == s3Provider && next.Enabled {
		location, err := s.deps.Locations.RequireTestedS3Location(scope, owner, next)
		if err != nil {
			return next, err
		}
		if location == nil {
			return next, ErrUnavailable
		}
		next.StorageLocationID = location.ID
	} else if next.Provider == s3Provider && storage.LocationDigest(next) == storage.LocationDigest(current) {
		next.StorageLocationID = current.StorageLocationID
	}
	return next, nil
}
func (s *Service) activateLocation(scope, owner string, next, current storage.Settings) error {
	if next.Provider == s3Provider && next.StorageLocationID != "" {
		return s.store.ActivateStorageLocation(scope, owner, next.StorageLocationID, next.Enabled)
	}
	if current.Provider == s3Provider && current.StorageLocationID != "" {
		return s.store.ActivateStorageLocation(scope, owner, "", false)
	}
	return nil
}
