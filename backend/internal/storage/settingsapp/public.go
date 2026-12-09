package settingsapp

import (
	"strings"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

func (s *Service) publicUserOSSSetting(setting *model.UserOSSSetting, value storage.Settings, ownerID string, allowUserS3 bool) (PublicOSSSetting, error) {
	if err := s.ready(); err != nil {
		return PublicOSSSetting{}, err
	}
	result := PublicOSSSetting{
		Enabled:            value.Enabled,
		Provider:           value.Provider,
		Region:             value.Region,
		Endpoint:           value.Endpoint,
		CDNBaseURL:         value.CDNBaseURL,
		Bucket:             value.Bucket,
		AccessKeyID:        value.AccessKeyID,
		HasAccessKeySecret: strings.TrimSpace(value.AccessKeySecret) != "",
		PublicBaseURL:      value.PublicBaseURL,
		PathPrefix:         value.PathPrefix,
		S3Preset:           value.S3Preset,
		PathStyle:          value.PathStyle,
		HasSessionToken:    value.SessionToken != "",
		StorageLocationID:  value.StorageLocationID,
		AllowUserS3:        allowUserS3,
		CDNAuthMode:        value.Delivery.CDNAuthMode,
		RequireCDN:         value.Delivery.RequireCDN,
		AllowPrivateProxy:  value.Delivery.AllowPrivateProxy,
	}
	if value.Provider == s3Provider && !allowUserS3 {
		result.Enabled = false
	}
	if setting != nil {
		result.UpdatedBy = setting.UserID
		result.CreatedAt = setting.CreatedAt
		result.UpdatedAt = setting.UpdatedAt
	}
	location, err := s.deps.Locations.LocationPublicInfo("user", ownerID, value.StorageLocationID)
	if err != nil {
		return PublicOSSSetting{}, err
	}
	result.TestedAt, result.TestedDigest = location.TestedAt, location.TestedDigest
	result.HistoryCount, result.ReferencedResourceCount = location.HistoryCount, location.ReferencedResourceCount
	return result, nil
}

func (s *Service) publicOSSSetting(setting *model.SystemSetting, value storage.Settings, scope string, ownerID string) (PublicOSSSetting, error) {
	if err := s.ready(); err != nil {
		return PublicOSSSetting{}, err
	}
	result := PublicOSSSetting{
		Enabled:            value.Enabled,
		Provider:           value.Provider,
		Region:             value.Region,
		Endpoint:           value.Endpoint,
		CDNBaseURL:         value.CDNBaseURL,
		Bucket:             value.Bucket,
		AccessKeyID:        value.AccessKeyID,
		HasAccessKeySecret: strings.TrimSpace(value.AccessKeySecret) != "",
		PublicBaseURL:      value.PublicBaseURL,
		PathPrefix:         value.PathPrefix,
		S3Preset:           value.S3Preset,
		PathStyle:          value.PathStyle,
		HasSessionToken:    value.SessionToken != "",
		StorageLocationID:  value.StorageLocationID,
		AllowUserS3:        value.AllowUserS3,
		CDNAuthMode:        value.Delivery.CDNAuthMode,
		RequireCDN:         value.Delivery.RequireCDN,
		AllowPrivateProxy:  value.Delivery.AllowPrivateProxy,
	}
	if setting != nil {
		result.UpdatedBy = setting.UpdatedBy
		result.CreatedAt = setting.CreatedAt
		result.UpdatedAt = setting.UpdatedAt
	}
	location, err := s.deps.Locations.LocationPublicInfo(scope, ownerID, value.StorageLocationID)
	if err != nil {
		return PublicOSSSetting{}, err
	}
	result.TestedAt, result.TestedDigest = location.TestedAt, location.TestedDigest
	result.HistoryCount, result.ReferencedResourceCount = location.HistoryCount, location.ReferencedResourceCount
	return result, nil
}

func (s *Service) ReadPlatformStorageSetting() (storage.Settings, error) {
	_, v, e := s.LoadPlatformSetting()
	return v, e
}
func (s *Service) ReadUserStorageSetting(owner string) (storage.Settings, error) {
	_, v, e := s.LoadUserSetting(owner)
	return v, e
}
func (s *Service) StorageSettingFromRequest(req storage.SettingsRequest, current storage.Settings) (storage.Settings, error) {
	if err := s.ready(); err != nil {
		return storage.Settings{}, err
	}
	return SettingFromRequest(req, current)
}
