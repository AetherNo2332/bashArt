package settingsapp

import (
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/storage"
)

func SettingFromRequest(req OSSSettingRequest, current storage.Settings) (storage.Settings, error) {
	next := storage.NormalizeSettings(storage.Settings{
		Enabled:         req.Enabled,
		Provider:        strings.TrimSpace(req.Provider),
		Region:          strings.TrimSpace(req.Region),
		Endpoint:        strings.TrimRight(strings.TrimSpace(req.Endpoint), "/"),
		CDNBaseURL:      strings.TrimRight(strings.TrimSpace(req.CDNBaseURL), "/"),
		Bucket:          strings.TrimSpace(req.Bucket),
		AccessKeyID:     strings.TrimSpace(req.AccessKeyID),
		AccessKeySecret: strings.TrimSpace(req.AccessKeySecret),
		PublicBaseURL:   strings.TrimRight(strings.TrimSpace(req.PublicBaseURL), "/"),
		PathPrefix:      strings.Trim(strings.TrimSpace(req.PathPrefix), "/"),
		S3Preset:        strings.TrimSpace(req.S3Preset),
		PathStyle:       req.PathStyle,
		SessionToken:    strings.TrimSpace(req.SessionToken),
		AllowUserS3:     req.AllowUserS3,
		Delivery:        storage.DeliverySettings{CDNAuthMode: strings.ToLower(strings.TrimSpace(req.CDNAuthMode)), RequireCDN: req.RequireCDN, AllowPrivateProxy: req.AllowPrivateProxy},
	})
	if err := validateSettingOptions(next); err != nil {
		return next, err
	}
	current = storage.NormalizeSettings(current)
	// 同一云厂商修改存储位置时，留空仍表示保留现有密钥；切换厂商时不能复用。
	if next.AccessKeySecret == "" && next.Provider == current.Provider {
		next.AccessKeySecret = current.AccessKeySecret
	}
	if next.SessionToken == "" && next.Provider == current.Provider {
		next.SessionToken = current.SessionToken
	}
	if next.Provider == volcengineTOSProvider {
		// 火山引擎 TOS 固定使用长期 AK/SK 和 virtual-hosted 访问，不保存 S3 专用选项。
		next.SessionToken = ""
		next.PathStyle = false
	}
	if next.Enabled {
		if err := validateEnabledSetting(next); err != nil {
			return next, err
		}
	}
	return next, nil
}

func validateOSSSettingLocation(value storage.Settings) error {
	if value.Bucket == "" {
		return kernel.BadAuthRequest("请填写对象存储 Bucket")
	}
	if value.Endpoint == "" {
		switch value.Provider {
		case tencentCOSProvider:
			return kernel.BadAuthRequest("请填写腾讯云 COS Region 或 Endpoint")
		case qiniuKodoProvider:
			return kernel.BadAuthRequest("请填写七牛云 Kodo 上传 Endpoint")
		case volcengineTOSProvider:
			return kernel.BadAuthRequest("请填写火山引擎 TOS Region 或 Endpoint")
		case s3Provider:
			return kernel.BadAuthRequest("请填写 S3 Endpoint 服务根 URL")
		default:
			return kernel.BadAuthRequest("请填写阿里云 OSS Endpoint")
		}
	}
	if value.Provider == s3Provider && value.Region == "" {
		return kernel.BadAuthRequest("请填写 S3 Region")
	}
	if value.Provider == volcengineTOSProvider {
		return storage.ValidateVolcengineTOSLocation(value)
	}
	return nil
}

func archiveOSSProviderCredentials(next storage.Settings, current storage.Settings) storage.Settings {
	next.ArchivedCredentials = storage.CloneCredentials(current.ArchivedCredentials)
	if current.Provider != next.Provider && (current.AccessKeyID != "" || current.AccessKeySecret != "") {
		if next.ArchivedCredentials == nil {
			next.ArchivedCredentials = make(map[string]storage.Credentials)
		}
		next.ArchivedCredentials[current.Provider] = storage.Credentials{AccessKeyID: current.AccessKeyID, AccessKeySecret: current.AccessKeySecret}
	}
	delete(next.ArchivedCredentials, next.Provider)
	return next
}

func DefaultSetting() storage.Settings {
	return storage.Settings{Provider: aliyunOSSProvider, PathPrefix: defaultOSSPathPrefix}
}

func supportedOSSProvider(provider string) bool {
	switch provider {
	case aliyunOSSProvider, tencentCOSProvider, qiniuKodoProvider, volcengineTOSProvider, s3Provider:
		return true
	}
	return false
}

// SupportedProvider is shared with resource setting admission.
func SupportedProvider(provider string) bool { return supportedOSSProvider(provider) }

// ArchiveProviderCredentials preserves credentials when switching providers.
func ArchiveProviderCredentials(next, current storage.Settings) storage.Settings {
	return archiveOSSProviderCredentials(next, current)
}

func validateSettingOptions(next storage.Settings) error {
	if next.Delivery.CDNAuthMode != "" && next.Delivery.CDNAuthMode != "public" && next.Delivery.CDNAuthMode != "qiniu" {
		return kernel.BadAuthRequest("CDN 鉴权方式无效，仅支持 public 或 qiniu")
	}
	if !supportedOSSProvider(next.Provider) {
		return kernel.BadAuthRequest(unsupportedOSSProviderMessage)
	}
	if next.Provider == s3Provider {
		switch next.S3Preset {
		case "aws", "r2", "b2", "rustfs", "custom":
		default:
			return kernel.BadAuthRequest("S3 预设无效")
		}
	}

	return nil
}
func validateEnabledSetting(next storage.Settings) error {
	if err := validateOSSSettingLocation(next); err != nil {
		return err
	}
	var endpointErr error
	if next.Provider == s3Provider || next.Provider == volcengineTOSProvider {
		_, endpointErr = storage.ValidateStorageEndpoint(next.Endpoint)
	} else {
		_, endpointErr = outbound.ValidateOutboundURLForAPI(next.Endpoint)
	}
	if endpointErr != nil {
		return endpointErr
	}
	if next.CDNBaseURL != "" {
		if _, err := storage.OssCDNBaseURL(next.CDNBaseURL); err != nil {
			return kernel.BadAuthRequest(err.Error())
		}
		if _, err := outbound.ValidateOutboundURLForAPI(next.CDNBaseURL); err != nil {
			return err
		}
	}
	if next.AccessKeyID == "" {
		return kernel.BadAuthRequest("请填写访问密钥 AccessKey")
	}
	if next.AccessKeySecret == "" {
		return kernel.BadAuthRequest("请填写访问密钥 SecretKey")
	}
	return nil
}
