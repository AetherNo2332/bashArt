package app

// 方舟素材库配置的 app 门面。配置值类型、读写、校验与加解密编排都在 internal/ark，
// 这里只保留 service 包与 handler 依赖的类型别名和方法转发。

import (
	"yingce/backend/internal/ark"
	"yingce/backend/internal/model"
)

type (
	ArkPrivateAssetSettingRequest = ark.SettingRequest
	PublicArkPrivateAssetSetting  = ark.PublicSetting
)

func (s *Service) AdminArkPrivateAssetSetting(actor *model.User) (*PublicArkPrivateAssetSetting, error) {
	if s == nil || s.ArkRuntime == nil {
		return nil, ark.ErrUnavailable
	}
	if err := s.ArkRuntime.Ready(); err != nil {
		return nil, err
	}
	return s.ArkRuntime.AdminSetting(actor)
}

func (s *Service) UpdateArkPrivateAssetSetting(actor *model.User, req ArkPrivateAssetSettingRequest) (*PublicArkPrivateAssetSetting, error) {
	if s == nil || s.ArkRuntime == nil {
		return nil, ark.ErrUnavailable
	}
	if err := s.ArkRuntime.Ready(); err != nil {
		return nil, err
	}
	return s.ArkRuntime.UpdateSetting(actor, req)
}

// readArkPrivateAssetSetting 是 ark.LoadSetting 的 app 内转发，供 provider 侧编排与测试使用。
func (s *Service) readArkPrivateAssetSetting() (*model.SystemSetting, ark.Setting, error) {
	if s == nil || s.ArkRuntime == nil {
		return nil, ark.Setting{}, ark.ErrUnavailable
	}
	if err := s.ArkRuntime.Ready(); err != nil {
		return nil, ark.Setting{}, err
	}
	return s.ArkRuntime.LoadSetting()
}
