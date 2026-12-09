package channeladmin

import (
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

// ChannelMediaTransport reads the authoritative channel transport policy.
func (s *Service) ChannelMediaTransport(id string) (*generation.ReferenceMediaTransport, error) {
	if s == nil || s.repo == nil {
		return nil, kernel.NewAppError(503, "渠道管理服务未配置")
	}
	return s.channelMediaTransport(id)
}
