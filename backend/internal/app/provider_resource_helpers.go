package app

import (
	"errors"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

// ResourceForUser 是 Provider worker 读取资源时必须经过的 service 层归属校验。
func (s *Service) ResourceForUser(actor *model.User, id string) (*model.Resource, error) {
	if actor == nil || actor.ID == "" {
		return nil, errors.New("用户身份无效")
	}
	resource, err := s.repo.ResourceForUser(actor.ID, id)
	if err != nil {
		return nil, err
	}
	// 被隔离审核的内容不能进入生成链路。
	if err := s.requireResourceNotQuarantined(resource); err != nil {
		return nil, err
	}
	return resource, nil
}

// providerResourceURL 只能接收已经完成用户归属和 ready 状态校验的资源，
// 并为上游签发短时地址；它不是绕过权限校验的通用资源 URL 生成器。
// expiresAt 为零值时使用后台「厂商访问地址有效期」（默认 4 小时），非零时只能进一步缩短。
func (s *Service) providerResourceURL(resource *model.Resource, expiresAt time.Time) (string, error) {
	// 所有「把资源交给上游模型」的路径都经过这里签名，因此隔离在这里兜底：
	// 即使调用方绕过 service 层的归属校验，也拿不到受隔离资源的上游地址。
	if err := s.requireResourceNotQuarantined(resource); err != nil {
		return "", err
	}
	access, err := s.resolveResourceAccess(resource, ResourceAccessOptions{Purpose: assets.PurposeProvider, ExpiresAt: expiresAt})
	if err != nil {
		return "", err
	}
	return access.URL, nil
}
