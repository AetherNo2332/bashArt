// 资源对应的对象存储配置解析：系统存储、用户自有存储与历史位置。

package resource

import (
	"errors"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

func (s *Service) ActiveOSSSetting() (storage.Settings, error) {
	setting, err := s.deps.Settings.System()
	if err != nil {
		return storage.Settings{}, err
	}
	return validateActiveOSSSetting(setting, "管理员尚未启用 OSS", "平台 OSS 配置不完整，请联系管理员")
}

func (s *Service) ActiveResourceOSSSetting(userID string) (storage.Settings, string, bool, error) {
	userSetting, value, err := s.deps.Settings.User(userID)
	if err != nil {
		return storage.Settings{}, "", false, err
	}
	systemValue, err := s.deps.Settings.System()
	if err != nil {
		return storage.Settings{}, "", false, err
	}
	userAllowed := value.Provider != s3Provider || systemValue.AllowUserS3
	if userSetting != "" && value.Enabled && userAllowed {
		value, err = validateActiveOSSSetting(value, "用户 OSS 尚未启用", "你的 OSS 配置不完整")
		return value, kernel.FirstNonEmpty(value.StorageLocationID, userSetting), true, err
	}
	if !systemValue.Enabled {
		return storage.Settings{}, "", false, nil
	}
	systemValue, err = validateActiveOSSSetting(systemValue, "管理员尚未启用 OSS", "平台 OSS 配置不完整，请联系管理员")
	return systemValue, systemValue.StorageLocationID, true, err
}

func (s *Service) OSSSettingForResource(userID string, resource *model.Resource) (storage.Settings, error) {
	var setting storage.Settings
	var err error
	if resource.StorageSettingID != "" {
		setting, err = s.deps.Settings.Location(resource.StorageSettingID)
		if errors.Is(err, ErrNotFound) {
			setting, err = s.deps.Settings.UserVersion(userID, resource.StorageSettingID)
		}
		if err == nil {
			_, current, currentErr := s.deps.Settings.User(userID)
			if currentErr != nil {
				return storage.Settings{}, currentErr
			}
			// 密钥固定在资源绑定的历史版本；只有存储位置完全一致时，才允许沿用当前 CDN。
			if resourceStorageMatches(current, resource) {
				setting.CDNBaseURL = current.CDNBaseURL
				// CDN 的鉴权方式和回退策略属于分发配置，而不是资源创建时的
				// 凭据。存储位置未变时沿用当前策略，避免历史资源因管理员
				// 刚补齐 CDN 鉴权配置而继续回源。
				setting.Delivery = current.Delivery
			}
		}
	} else {
		// 早期资源没有 StorageSettingID，但资源本身仍记录了 provider/endpoint/bucket。
		// 先从用户 OSS 历史版本中按存储位置反查，不能把当前七牛配置猜给历史阿里云对象。
		setting, err = s.userOSSSettingForResource(userID, resource)
		if errors.Is(err, ErrNotFound) {
			setting, err = s.deps.Settings.System()
		}
	}
	if err != nil {
		return storage.Settings{}, err
	}
	resourceProvider := strings.ToLower(strings.TrimSpace(resource.Provider))
	resourceMatchesSetting := resourceStorageMatches(setting, resource)
	setting, err = ossSettingForProvider(setting, kernel.FirstNonEmpty(resource.Provider, setting.Provider))
	if err != nil {
		return storage.Settings{}, err
	}
	setting.Endpoint = kernel.FirstNonEmpty(resource.Endpoint, setting.Endpoint)
	setting.Bucket = kernel.FirstNonEmpty(resource.Bucket, setting.Bucket)
	if setting.Provider == volcengineTOSProvider {
		// 资源不记录地域；平台换地域后旧资源仍按自身域名里的地域签名。
		if region, ok := storage.VolcengineTOSRegionFromEndpoint(setting.Endpoint); ok {
			setting.Region = region
		}
	}
	// CDN 是具体存储位置的出口，不得在 provider/endpoint/bucket 不匹配时继续沿用，
	// 否则切换到七牛后会把历史阿里云 objectKey 拼成七牛域名。
	if !resourceMatchesSetting || (resourceProvider != "" && resourceProvider != setting.Provider) {
		setting.CDNBaseURL = ""
	}
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return storage.Settings{}, errors.New("对象存储访问密钥不可用")
	}
	return setting, nil
}

func (s *Service) userOSSSettingForResource(userID string, resource *model.Resource) (storage.Settings, error) {
	settings, err := s.deps.Settings.UserHistory(userID)
	if err != nil {
		return storage.Settings{}, err
	}
	for index := range settings {
		value, valueErr := s.deps.Settings.UserValue(&settings[index])
		if valueErr != nil {
			return storage.Settings{}, valueErr
		}
		if resourceStorageMatches(value, resource) {
			return value, nil
		}
	}
	return storage.Settings{}, ErrNotFound
}

func resourceStorageMatches(setting storage.Settings, resource *model.Resource) bool {
	if resource == nil {
		return false
	}
	return storage.StorageLocationMatches(setting, resource.Provider, resource.Endpoint, resource.Bucket)
}

func ossSettingForProvider(setting storage.Settings, provider string) (storage.Settings, error) {
	return storage.SettingForProvider(setting, provider)
}

func validateActiveOSSSetting(setting storage.Settings, disabledMessage string, incompleteMessage string) (storage.Settings, error) {
	return storage.ValidateActiveSetting(setting, supportedOSSProvider, disabledMessage, unsupportedOSSProviderMessage, incompleteMessage)
}
