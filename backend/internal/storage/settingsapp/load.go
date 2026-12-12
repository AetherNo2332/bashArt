package settingsapp

import (
	"encoding/json"
	"errors"
	"strings"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

func (s *Service) LoadPlatformSetting() (*model.SystemSetting, storage.Settings, error) {
	if err := s.ready(); err != nil {
		return nil, storage.Settings{}, err
	}
	setting, err := s.store.SystemSetting(ossSettingKey)
	if errors.Is(err, ErrNotFound) {
		return nil, storage.NormalizeSettings(DefaultSetting()), nil
	}
	if err != nil {
		return nil, storage.Settings{}, err
	}
	if setting == nil {
		return nil, storage.Settings{}, ErrUnavailable
	}
	value := DefaultSetting()
	if strings.TrimSpace(setting.ValueJSON) != "" {
		if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
			return nil, storage.Settings{}, errors.New("平台 OSS 配置格式无效")
		}
	}
	needsMigration, err := s.DecryptStorageSetting(&value)
	if err != nil {
		return nil, storage.Settings{}, err
	}
	if needsMigration {
		migrated, err := s.EncryptStorageSetting(value)
		if err != nil {
			return nil, storage.Settings{}, err
		}
		encoded, err := json.Marshal(migrated)
		if err != nil {
			return nil, storage.Settings{}, err
		}
		setting.ValueJSON = string(encoded)
		if err := s.store.SaveSystemSetting(setting); err != nil {
			return nil, storage.Settings{}, err
		}
	}
	return setting, storage.NormalizeSettings(value), nil
}

func (s *Service) LoadUserSetting(userID string) (*model.UserOSSSetting, storage.Settings, error) {
	if err := s.ready(); err != nil {
		return nil, storage.Settings{}, err
	}
	setting, err := s.store.LatestUserOSSSetting(userID)
	if errors.Is(err, ErrNotFound) {
		return nil, storage.NormalizeSettings(DefaultSetting()), nil
	}
	if err != nil {
		return nil, storage.Settings{}, err
	}
	if setting == nil {
		return nil, storage.Settings{}, ErrUnavailable
	}
	value, err := s.UserSettingValue(setting)
	return setting, value, err
}

func (s *Service) LoadUserSettingByID(userID string, id string) (*model.UserOSSSetting, storage.Settings, error) {
	if err := s.ready(); err != nil {
		return nil, storage.Settings{}, err
	}
	setting, err := s.store.UserOSSSettingForUser(userID, id)
	if err != nil {
		return nil, storage.Settings{}, err
	}
	if setting == nil {
		return nil, storage.Settings{}, ErrUnavailable
	}
	value, err := s.UserSettingValue(setting)
	return setting, value, err
}

func (s *Service) UserSettingValue(setting *model.UserOSSSetting) (storage.Settings, error) {
	if err := s.ready(); err != nil {
		return storage.Settings{}, err
	}
	if setting == nil {
		return storage.Settings{}, ErrUnavailable
	}
	value := DefaultSetting()
	if strings.TrimSpace(setting.ValueJSON) != "" {
		if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
			return storage.Settings{}, errors.New("用户 OSS 配置格式无效")
		}
	}
	if _, err := s.DecryptStorageSetting(&value); err != nil {
		return storage.Settings{}, err
	}
	value.Enabled = setting.Enabled
	return storage.NormalizeSettings(value), nil
}
