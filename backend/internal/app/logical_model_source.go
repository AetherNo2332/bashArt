package app

import "yingce/backend/internal/logicalmodel"

func (s *Service) applyLogicalModelSource(req *LogicalModelRequest, sourceChannelModelID string, creating bool) (string, error) {
	source, err := s.repo.ChannelModel(sourceChannelModelID)
	if err != nil {
		return "", BadAuthRequest("系统渠道模型不存在")
	}
	if _, err := s.repo.AdminSystemChannel(source.ChannelID); err != nil {
		return "", BadAuthRequest("前台模型只能同步系统渠道模型")
	}
	spec, err := channelModelCapabilitySpec(*source, s.protocolRegistry())
	if err != nil {
		return "", err
	}
	defaults, err := channelModelDefaultOptions(*source, spec, s.protocolRegistry())
	if err != nil {
		return "", err
	}
	return logicalmodel.ApplySource(req, *source, spec, defaults, creating), nil
}
