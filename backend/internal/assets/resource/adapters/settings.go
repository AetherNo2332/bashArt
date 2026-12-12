// Package adapters binds resource capability ports to persistence-neutral
// stores and composition-owned authorities. It never imports repository or gorm.
package adapters

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

// SettingsStore supplies user OSS setting rows with the resource sentinel
// mapping already applied. The concrete owner is a repository scoped store.
type SettingsStore interface {
	LatestUserSetting(string) (*model.UserOSSSetting, error)
	UserSettingForUser(string, string) (*model.UserOSSSetting, error)
	UserSettingHistory(string) ([]model.UserOSSSetting, error)
}

// SettingsDependencies names each authority the resource settings port needs.
// System, Decrypt and Location stay function ports so composition keeps the
// process-wide owner and its error mapping.
type SettingsDependencies struct {
	Store    SettingsStore
	System   func() (storage.Settings, error)
	Decrypt  func(*storage.Settings) (bool, error)
	Location func(string) (storage.Settings, error)
}

// Settings implements resource.SettingsPort.
type Settings struct{ deps SettingsDependencies }

var _ resource.SettingsPort = Settings{}

// NewSettings binds the settings port to its store and owner functions.
func NewSettings(deps SettingsDependencies) Settings { return Settings{deps: deps} }

func (s Settings) System() (storage.Settings, error) {
	if s.deps.System == nil {
		return storage.Settings{}, resource.ErrUnavailable
	}
	return s.deps.System()
}

func (s Settings) User(userID string) (string, storage.Settings, error) {
	if storage.NilPort(s.deps.Store) {
		return "", storage.Settings{}, resource.ErrUnavailable
	}
	row, err := s.deps.Store.LatestUserSetting(userID)
	if errors.Is(err, resource.ErrNotFound) {
		return "", storage.NormalizeSettings(storage.Settings{}), nil
	}
	if err != nil {
		return "", storage.Settings{}, err
	}
	value, err := s.UserValue(row)
	return row.ID, value, err
}

func (s Settings) UserVersion(userID, id string) (storage.Settings, error) {
	if storage.NilPort(s.deps.Store) {
		return storage.Settings{}, resource.ErrUnavailable
	}
	row, err := s.deps.Store.UserSettingForUser(userID, id)
	if err != nil {
		return storage.Settings{}, err
	}
	return s.UserValue(row)
}

func (s Settings) UserValue(row *model.UserOSSSetting) (storage.Settings, error) {
	if row == nil {
		return storage.Settings{}, resource.ErrNotFound
	}
	if s.deps.Decrypt == nil {
		return storage.Settings{}, resource.ErrUnavailable
	}
	value := storage.Settings{Provider: "aliyun", PathPrefix: "open-ai-canvas"}
	if strings.TrimSpace(row.ValueJSON) != "" {
		if err := json.Unmarshal([]byte(row.ValueJSON), &value); err != nil {
			return storage.Settings{}, errors.New("用户 OSS 配置格式无效")
		}
	}
	if _, err := s.deps.Decrypt(&value); err != nil {
		return storage.Settings{}, err
	}
	value.Enabled = row.Enabled
	return storage.NormalizeSettings(value), nil
}

func (s Settings) Location(id string) (storage.Settings, error) {
	if s.deps.Location == nil {
		return storage.Settings{}, resource.ErrUnavailable
	}
	return s.deps.Location(id)
}

func (s Settings) UserHistory(userID string) ([]model.UserOSSSetting, error) {
	if storage.NilPort(s.deps.Store) {
		return nil, resource.ErrUnavailable
	}
	return s.deps.Store.UserSettingHistory(userID)
}
