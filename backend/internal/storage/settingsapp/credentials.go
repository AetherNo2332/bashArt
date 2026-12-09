package settingsapp

import (
	"strings"
	settingssecret "yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/storage"
)

func (s *Service) EncryptStorageSetting(value storage.Settings) (storage.Settings, error) {
	if err := s.ready(); err != nil {
		return storage.Settings{}, err
	}
	var err error
	value.AccessKeySecret, err = s.deps.Secrets.EncryptSettingSecret(value.AccessKeySecret)
	if err != nil {
		return storage.Settings{}, err
	}
	value.SessionToken, err = s.deps.Secrets.EncryptSettingSecret(value.SessionToken)
	if err != nil {
		return storage.Settings{}, err
	}
	value.ArchivedCredentials = storage.CloneCredentials(value.ArchivedCredentials)
	for provider, credentials := range value.ArchivedCredentials {
		credentials.AccessKeySecret, err = s.deps.Secrets.EncryptSettingSecret(credentials.AccessKeySecret)
		if err != nil {
			return storage.Settings{}, err
		}
		value.ArchivedCredentials[provider] = credentials
	}
	return value, nil
}

func (s *Service) DecryptStorageSetting(value *storage.Settings) (bool, error) {
	if value == nil {
		return false, ErrUnavailable
	}
	if err := s.ready(); err != nil {
		return false, err
	}
	needsMigration := value.AccessKeySecret != "" && !strings.HasPrefix(value.AccessKeySecret, settingssecret.EncryptedSettingPrefix)
	secret, err := s.deps.Secrets.DecryptSettingSecret(value.AccessKeySecret)
	if err != nil {
		return false, err
	}
	value.AccessKeySecret = secret
	if value.SessionToken != "" && !strings.HasPrefix(value.SessionToken, settingssecret.EncryptedSettingPrefix) {
		needsMigration = true
	}
	value.SessionToken, err = s.deps.Secrets.DecryptSettingSecret(value.SessionToken)
	if err != nil {
		return false, err
	}
	value.ArchivedCredentials = storage.CloneCredentials(value.ArchivedCredentials)
	for provider, credentials := range value.ArchivedCredentials {
		if credentials.AccessKeySecret != "" && !strings.HasPrefix(credentials.AccessKeySecret, settingssecret.EncryptedSettingPrefix) {
			needsMigration = true
		}
		credentials.AccessKeySecret, err = s.deps.Secrets.DecryptSettingSecret(credentials.AccessKeySecret)
		if err != nil {
			return false, err
		}
		value.ArchivedCredentials[provider] = credentials
	}
	return needsMigration, nil
}
