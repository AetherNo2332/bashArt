package app

// 方舟素材库配置的 app 门面。配置值类型、读写、校验与加解密编排都在 internal/ark，
// 这里只保留 service 包与 handler 依赖的类型别名和方法转发。

import (
	"yingce/backend/internal/ark"
	"yingce/backend/internal/model"
)

const arkPrivateAssetSettingKey = ark.SettingKey

type (
	ArkPrivateAssetSettingRequest = ark.SettingRequest
	PublicArkPrivateAssetSetting  = ark.PublicSetting
)

func (s *Service) AdminArkPrivateAssetSetting(actor *model.User) (*PublicArkPrivateAssetSetting, error) {
	return s.arkService().AdminSetting(actor)
}

func (s *Service) UpdateArkPrivateAssetSetting(actor *model.User, req ArkPrivateAssetSettingRequest) (*PublicArkPrivateAssetSetting, error) {
	return s.arkService().UpdateSetting(actor, req)
}

// readArkPrivateAssetSetting 是 ark.LoadSetting 的 app 内转发，供 provider 侧编排与测试使用。
func (s *Service) readArkPrivateAssetSetting() (*model.SystemSetting, ark.Setting, error) {
	return s.arkService().LoadSetting()
}

// saveArkPrivateAssetSetting 是 ark.SaveSetting 的 app 内转发。
func (s *Service) saveArkPrivateAssetSetting(record *model.SystemSetting, value ark.Setting) error {
	return s.arkService().SaveSetting(record, value)
}
