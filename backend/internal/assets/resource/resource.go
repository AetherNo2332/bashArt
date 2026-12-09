package resource

import (
	"net/url"
	"strings"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

type ResourceStream = assets.ResourceStream

type ResourceDelivery = assets.ResourceDelivery

func (s *Service) Resources(userID string, limit int) ([]model.Resource, error) {
	resources, err := s.repo.Resources(userID, limit)
	for index := range resources {
		resources[index].PublicURL = ""
	}
	return resources, err
}

func (s *Service) Resource(userID string, id string) (*model.Resource, error) {
	resource, err := s.repo.ResourceForUser(userID, id)
	if resource != nil {
		resource.PublicURL = ""
	}
	return resource, err
}

// 服务器访问地址是本服务对外暴露的根地址，由管理员自行决定，
// 允许本机、局域网或任意主机；这里只校验格式，不套用出站私网策略。

func ossObjectKey(setting storage.Settings, userID string, kind string, fileName string, mimeType string, now time.Time) string {
	return assets.OSSObjectKey(setting.PathPrefix, userID, kind, fileName, mimeType, now, kernel.NewID())
}

func NormalizeSingleByteRange(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 128 || !strings.HasPrefix(value, "bytes=") || strings.Contains(value, ",") {
		return ""
	}
	start, end, ok := strings.Cut(strings.TrimPrefix(value, "bytes="), "-")
	if !ok || (start == "" && end == "") || !decimalDigits(start) || !decimalDigits(end) {
		return ""
	}
	return "bytes=" + start + "-" + end
}

func (s *Service) accessAuthority() assets.AccessAuthority {
	return assets.AccessAuthority{Settings: s.OSSSettingForResource, SystemSetting: s.deps.Settings.System, RuntimeSetting: s.deps.RuntimeSetting, SigningKey: s.deps.SigningKey}
}
func (s *Service) ResolveResourceAccess(res *model.Resource, opts assets.AccessOptions) (*assets.ResourceAccess, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	authority := s.accessAuthority()
	return authority.ResolveResourceAccess(res, opts)
}
func (s *Service) SignPublicResource(id, expires string) (string, error) {
	if err := s.available(); err != nil {
		return "", err
	}
	authority := s.accessAuthority()
	return authority.SignPublicResource(id, expires)
}
func (s *Service) VerifyPublicResourceSignature(id, expires, sig string) error {
	if err := s.available(); err != nil {
		return err
	}
	authority := s.accessAuthority()
	return authority.VerifyPublicResourceSignature(id, expires, sig)
}
func (s *Service) PublicResourceBaseURL() (*url.URL, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	authority := s.accessAuthority()
	return authority.PublicResourceBaseURL()
}

func decimalDigits(value string) bool {
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}
