package appearance

import (
	"encoding/json"
	"errors"
	"strings"
	"yingce/backend/internal/model"
)

const appearanceSettingKey = "appearance"

func (s *Service) Appearance() (*PublicAppearanceSetting, error) {
	setting, value, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	value = s.resolveAvailableAppearanceAssets(value)
	return PublicSetting(setting, value), nil
}

func (s *Service) AdminAppearance(actor *model.User) (*AdminAppearanceSetting, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	setting, value, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	value = s.resolveAvailableAppearanceAssets(value)
	result := &AdminAppearanceSetting{
		AppearanceSetting: value,
		Public:            *PublicSetting(setting, value),
		Configured:        setting != nil,
	}
	if setting != nil {
		result.UpdatedBy = setting.UpdatedBy
		result.CreatedAt = setting.CreatedAt
		result.UpdatedAt = setting.UpdatedAt
	}
	return result, nil
}

func (s *Service) UpdateAppearance(actor *model.User, value AppearanceSetting) (*AdminAppearanceSetting, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	value, err := NormalizeSetting(value)
	if err != nil {
		return nil, err
	}

	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	current, before, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	value, err = s.validateAppearanceReferences(actor, value, before)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	setting := model.SystemSetting{Key: appearanceSettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}
	if current != nil {
		setting.CreatedAt = current.CreatedAt
	}
	if err := s.repo.SaveSystemSetting(&setting); err != nil {
		return nil, err
	}
	if err := s.appendAppearanceAudit(actor, "appearance.update", "更新外观配置", before, value); err != nil {
		return nil, err
	}
	return s.AdminAppearance(actor)
}

func (s *Service) ResetAppearance(actor *model.User) (*AdminAppearanceSetting, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}

	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	_, before, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	if err := s.repo.DeleteSystemSetting(appearanceSettingKey); err != nil {
		return nil, err
	}
	after := DefaultSetting()
	if err := s.appendAppearanceAudit(actor, "appearance.reset", "恢复影策默认品牌标识", before, after); err != nil {
		return nil, err
	}
	return s.AdminAppearance(actor)
}

func (s *Service) readAppearance() (*model.SystemSetting, AppearanceSetting, error) {
	if !s.available() {
		return nil, AppearanceSetting{}, ErrRuntimeUnavailable
	}
	setting, err := s.repo.SystemSetting(appearanceSettingKey)
	if errors.Is(err, ErrRecordNotFound) {
		return nil, DefaultSetting(), nil
	}
	if err != nil {
		return nil, AppearanceSetting{}, err
	}
	value := DefaultSetting()
	// Decode stored themes without reusing built-in slice entries: omitted
	// fields must be migrated according to each stored theme's identity.
	value.SkinThemes = nil
	if strings.TrimSpace(setting.ValueJSON) == "" || json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return nil, AppearanceSetting{}, errors.New("外观配置格式无效")
	}
	return setting, NormalizeStoredSetting(value), nil
}

func (s *Service) BrandName() string {
	brandName, _ := s.appearanceIdentity()
	return brandName
}

func (s *Service) appearanceIdentity() (string, string) {
	_, value, err := s.readAppearance()
	if err != nil || strings.TrimSpace(value.BrandName) == "" {
		return DefaultBrandName, DefaultBrandSlug
	}
	return value.BrandName, value.BrandSlug
}

func (s *Service) DiagnosticBrandIdentity() (string, string) {
	if s == nil {
		return DefaultBrandName, DefaultBrandSlug
	}
	return s.appearanceIdentity()
}
