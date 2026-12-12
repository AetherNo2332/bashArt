package assets

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

// AccessAuthority is the single resource access and signature authority. Callers
// supply historical credential lookup and the process signing key, never signed URLs.
type AccessAuthority struct {
	Settings       func(string, *model.Resource) (storage.Settings, error)
	SystemSetting  func() (storage.Settings, error)
	RuntimeSetting func(storage.Settings) storage.Settings
	SigningKey     func() ([]byte, error)
}

func (s *AccessAuthority) ResolveResourceAccess(resource *model.Resource, options AccessOptions) (*ResourceAccess, error) {
	if resource == nil {
		return nil, kernel.NotFound("资源不存在")
	}
	var setting storage.Settings
	if resource.Provider != "local" {
		var err error
		setting, err = s.Settings(resource.UserID, resource)
		if err != nil {
			return nil, kernel.WrapAppError(503, "无法解析资源实际存储位置", err)
		}
		setting = s.RuntimeSetting(setting)
	} else {
		// 本地资源无需存储配置，只注入运行时策略，让平台签名地址同样遵循后台配置的有效期。
		setting.Runtime = s.RuntimeSetting(storage.Settings{}).Runtime
	}
	return ResolveAccess(resource, setting, options, time.Now().UTC(), func(variant ResourceVariant, expires time.Time) (string, error) {
		if options.Purpose == PurposeEcommerceExport {
			u := &url.URL{Path: "/api/resources/" + url.PathEscape(resource.ID) + "/file"}
			q := u.Query()
			q.Set("purpose", string(options.Purpose))
			u.RawQuery = q.Encode()
			return u.String(), nil
		}
		return s.platformURL(resource, variant, expires, options)
	})
}

func (s *AccessAuthority) platformURL(resource *model.Resource, variant ResourceVariant, expires time.Time, options AccessOptions) (string, error) {
	if options.Purpose != PurposeProvider {
		return s.sessionURL(resource.ID, variant, expires, options)
	}
	expiry := strconv.FormatInt(expires.Unix(), 10)
	signature, err := s.SignPublicResource(ProviderResourceSignatureInput(resource.ID, variant), expiry)
	if err != nil {
		return "", err
	}
	u := &url.URL{Path: "/api/public/resources/" + url.PathEscape(resource.ID) + "/file"}
	q := u.Query()
	q.Set("expires", expiry)
	q.Set("variant", string(variant))
	u.RawQuery = q.Encode()
	signed, err := url.Parse(storage.SignedApplicationURL(*u, signature))
	if err != nil {
		return "", err
	}
	base, err := s.PublicResourceBaseURL()
	if err != nil {
		return "", err
	}
	return base.ResolveReference(signed).String(), nil
}

func (s *AccessAuthority) sessionURL(id string, variant ResourceVariant, expires time.Time, options AccessOptions) (string, error) {
	u := &url.URL{Path: "/api/resources/" + url.PathEscape(id) + "/file"}
	q := u.Query()
	q.Set("variant", string(variant))
	q.Set("purpose", string(options.Purpose))
	if options.Session != "" {
		expiry := strconv.FormatInt(expires.Unix(), 10)
		sig, err := s.SignPublicResource(SessionResourceSignatureInput(id, variant, options.Purpose, options.Session), expiry)
		if err != nil {
			return "", err
		}
		q.Set("expires", expiry)
		u.RawQuery = q.Encode()
		return storage.SignedApplicationURL(*u, sig), nil
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (s *AccessAuthority) VerifyPublicResourceSignature(resourceID string, expires string, signature string) error {
	if strings.TrimSpace(signature) == "" || !decimalDigits(expires) {
		return kernel.Forbidden("匿名下载链接无效")
	}
	expiresAt, err := strconv.ParseInt(expires, 10, 64)
	if err != nil || time.Now().UTC().Unix() > expiresAt {
		return kernel.Forbidden("匿名下载链接已过期")
	}
	expected, err := s.SignPublicResource(resourceID, expires)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(expected), []byte(signature)) {
		return kernel.Forbidden("匿名下载链接无效")
	}
	return nil
}

func (s *AccessAuthority) SignPublicResource(resourceID string, expires string) (string, error) {
	key, err := s.SigningKey()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(resourceID + "\n" + expires))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func (s *AccessAuthority) PublicResourceBaseURL() (*url.URL, error) {
	setting, err := s.SystemSetting()
	if err != nil {
		return nil, err
	}
	raw := kernel.FirstNonEmpty(setting.PublicBaseURL, os.Getenv("CANVAS_PUBLIC_BASE_URL"))
	if raw == "" {
		return nil, kernel.BadAuthRequest("服务器本地存储尚未配置服务器访问地址，请设置 CANVAS_PUBLIC_BASE_URL 或在存储设置中配置公网访问地址（或改用 OSS 存储）")
	}
	return ValidatePublicResourceBaseURL(raw)
}

func ValidatePublicResourceBaseURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" {
		return nil, kernel.BadAuthRequest("服务器访问地址必须是完整的 http/https 地址")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return nil, kernel.BadAuthRequest("服务器访问地址只支持 http/https")
	}
	if parsed.User != nil {
		return nil, kernel.BadAuthRequest("服务器访问地址不能包含认证信息")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, kernel.BadAuthRequest("服务器访问地址不能包含查询参数或片段")
	}
	if strings.HasSuffix(strings.TrimRight(parsed.Path, "/"), "/api") {
		return nil, kernel.BadAuthRequest("服务器访问地址请填写根地址，不要包含 /api")
	}
	return parsed, nil
}

func decimalDigits(value string) bool {
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}
