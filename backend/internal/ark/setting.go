package ark

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// SettingKey 是方舟素材库管理配置在 system_settings 中的键。
const SettingKey = "ark_private_assets"

const (
	SiteVolcengine = "volcengine"
	SiteBytePlus   = "byteplus"
)

const (
	DefaultRealGroupLimit        = 5
	DefaultVirtualGroupLimit     = 10
	DefaultRealAuthorizationDays = 365
	MaxGroupLimit                = 200
	MaxAuthorizationDays         = 3650
	// MaxGroupPriceMicrocredits 是单组费用上限 100 万积分，防止误把微积分当积分录入后产生异常扣费。
	MaxGroupPriceMicrocredits = 1_000_000 * model.CreditScale
)

// SettingRequest 是管理端保存方舟素材库配置的入参。
type SettingRequest struct {
	Enabled bool `json:"enabled"`
	// RealEnabled / VirtualEnabled 分别开放用户自助创建真人、虚拟素材组；与可信素材自动同步（Enabled）相互独立。
	RealEnabled                   bool   `json:"realEnabled"`
	VirtualEnabled                bool   `json:"virtualEnabled"`
	RealGroupLimit                int    `json:"realGroupLimit"`
	VirtualGroupLimit             int    `json:"virtualGroupLimit"`
	BillingEnabled                bool   `json:"billingEnabled"`
	RealGroupPriceMicrocredits    int64  `json:"realGroupPriceMicrocredits"`
	VirtualGroupPriceMicrocredits int64  `json:"virtualGroupPriceMicrocredits"`
	RealReviewRequired            bool   `json:"realReviewRequired"`
	VirtualReviewRequired         bool   `json:"virtualReviewRequired"`
	RealAuthorizationDays         int    `json:"realAuthorizationDays"`
	Site                          string `json:"site"`
	CallbackBaseURL               string `json:"callbackBaseUrl"`
	Region                        string `json:"region"`
	ProjectName                   string `json:"projectName"`
	AccessKeyID                   string `json:"accessKeyId"`
	AccessKeySecret               string `json:"accessKeySecret"`
}

// PublicSetting 是返回给管理端的配置视图，永不包含明文 SecretKey。
type PublicSetting struct {
	Enabled                       bool      `json:"enabled"`
	RealEnabled                   bool      `json:"realEnabled"`
	VirtualEnabled                bool      `json:"virtualEnabled"`
	RealGroupLimit                int       `json:"realGroupLimit"`
	VirtualGroupLimit             int       `json:"virtualGroupLimit"`
	BillingEnabled                bool      `json:"billingEnabled"`
	RealGroupPriceMicrocredits    int64     `json:"realGroupPriceMicrocredits"`
	VirtualGroupPriceMicrocredits int64     `json:"virtualGroupPriceMicrocredits"`
	RealReviewRequired            bool      `json:"realReviewRequired"`
	VirtualReviewRequired         bool      `json:"virtualReviewRequired"`
	RealAuthorizationDays         int       `json:"realAuthorizationDays"`
	Site                          string    `json:"site"`
	CallbackBaseURL               string    `json:"callbackBaseUrl"`
	Region                        string    `json:"region"`
	ProjectName                   string    `json:"projectName"`
	AccessKeyID                   string    `json:"accessKeyId"`
	HasAccessKeySecret            bool      `json:"hasAccessKeySecret"`
	UpdatedBy                     string    `json:"updatedBy"`
	CreatedAt                     time.Time `json:"createdAt"`
	UpdatedAt                     time.Time `json:"updatedAt"`
}

// DefaultSetting 返回未配置时的方舟素材库默认值。
func DefaultSetting() Setting {
	return Setting{
		RealGroupLimit:        DefaultRealGroupLimit,
		VirtualGroupLimit:     DefaultVirtualGroupLimit,
		RealReviewRequired:    true,
		VirtualReviewRequired: true,
		RealAuthorizationDays: DefaultRealAuthorizationDays,
	}
}

// NormalizeSetting 统一站点、地址和上限的规范化规则。
func NormalizeSetting(value Setting) Setting {
	value.Site = strings.ToLower(strings.TrimSpace(value.Site))
	if value.Site == "" {
		value.Site = SiteVolcengine
	}
	value.CallbackBaseURL = strings.TrimRight(strings.TrimSpace(value.CallbackBaseURL), "/")
	value.Region = strings.ToLower(strings.TrimSpace(value.Region))
	value.ProjectName = strings.TrimSpace(value.ProjectName)
	value.AccessKeyID = strings.TrimSpace(value.AccessKeyID)
	value.AccessKeySecret = strings.TrimSpace(value.AccessKeySecret)
	value.DefaultGroupID = strings.TrimSpace(value.DefaultGroupID)
	if value.RealGroupLimit <= 0 {
		value.RealGroupLimit = DefaultRealGroupLimit
	}
	if value.VirtualGroupLimit <= 0 {
		value.VirtualGroupLimit = DefaultVirtualGroupLimit
	}
	if value.RealAuthorizationDays <= 0 {
		value.RealAuthorizationDays = DefaultRealAuthorizationDays
	}
	return value
}

// LoadSetting 读取并解密方舟素材库配置；历史明文 SecretKey 会就地迁移为密文。
func (s *Service) LoadSetting() (*model.SystemSetting, Setting, error) {
	record, err := s.store.SystemSetting(SettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, DefaultSetting(), nil
	}
	if err != nil {
		return nil, Setting{}, err
	}
	value := DefaultSetting()
	if strings.TrimSpace(record.ValueJSON) != "" {
		if err := json.Unmarshal([]byte(record.ValueJSON), &value); err != nil {
			return nil, Setting{}, errors.New("方舟素材库配置格式无效")
		}
	}
	secret, err := s.host.DecryptSecret(value.AccessKeySecret)
	if err != nil {
		return nil, Setting{}, err
	}
	needsMigration := value.AccessKeySecret != "" && secret == value.AccessKeySecret
	value.AccessKeySecret = secret
	value = NormalizeSetting(value)
	if needsMigration {
		if err := s.SaveSetting(record, value); err != nil {
			return nil, Setting{}, err
		}
	}
	return record, value, nil
}

// SaveSetting 规范化并加密后写入 system_settings。
func (s *Service) SaveSetting(record *model.SystemSetting, value Setting) error {
	stored := NormalizeSetting(value)
	secret, err := s.host.EncryptSecret(stored.AccessKeySecret)
	if err != nil {
		return err
	}
	stored.AccessKeySecret = secret
	encoded, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	record.ValueJSON = string(encoded)
	return s.store.SaveSystemSetting(record)
}

// SettingFromRequest 合并管理端入参与当前配置，并在落库前完成全部校验。
func (s *Service) SettingFromRequest(req SettingRequest, current Setting) (Setting, error) {
	next := NormalizeSetting(Setting{
		Enabled:                       req.Enabled,
		RealEnabled:                   req.RealEnabled,
		VirtualEnabled:                req.VirtualEnabled,
		RealGroupLimit:                req.RealGroupLimit,
		VirtualGroupLimit:             req.VirtualGroupLimit,
		BillingEnabled:                req.BillingEnabled,
		RealGroupPriceMicrocredits:    req.RealGroupPriceMicrocredits,
		VirtualGroupPriceMicrocredits: req.VirtualGroupPriceMicrocredits,
		RealReviewRequired:            req.RealReviewRequired,
		VirtualReviewRequired:         req.VirtualReviewRequired,
		RealAuthorizationDays:         req.RealAuthorizationDays,
		Site:                          req.Site,
		CallbackBaseURL:               req.CallbackBaseURL,
		Region:                        req.Region,
		ProjectName:                   req.ProjectName,
		AccessKeyID:                   req.AccessKeyID,
		AccessKeySecret:               req.AccessKeySecret,
	})
	if next.AccessKeySecret == "" && next.AccessKeyID == current.AccessKeyID {
		next.AccessKeySecret = current.AccessKeySecret
	}
	if err := applySettingLimits(&next, req, current); err != nil {
		return next, err
	}
	next = NormalizeSetting(next)
	if next.Site != SiteVolcengine && next.Site != SiteBytePlus {
		return next, kernel.BadAuthRequest("方舟站点只支持 volcengine（火山引擎）或 byteplus（BytePlus 海外站）")
	}
	if next.CallbackBaseURL != "" {
		if err := s.host.ValidatePublicBaseURL(next.CallbackBaseURL); err != nil {
			return next, kernel.BadAuthRequest("真人认证回调地址必须是有效的 HTTP(S) 根地址")
		}
	}
	if next.Region != "" {
		if _, err := ControlPlaneURL(next.Site, next.Region); err != nil {
			return next, kernel.BadAuthRequest(err.Error())
		}
	}
	for _, price := range []int64{req.RealGroupPriceMicrocredits, req.VirtualGroupPriceMicrocredits} {
		if price < 0 || price > MaxGroupPriceMicrocredits {
			return next, kernel.BadAuthRequest("素材组费用需在 0 到 1000000 积分之间")
		}
	}
	if !next.Enabled && !next.RealEnabled && !next.VirtualEnabled {
		return next, nil
	}
	if next.Region == "" {
		return next, kernel.BadAuthRequest("请填写方舟 Region")
	}
	if next.ProjectName == "" {
		return next, kernel.BadAuthRequest("请填写方舟 ProjectName")
	}
	if next.AccessKeyID == "" {
		return next, kernel.BadAuthRequest("请填写方舟素材库 AccessKey")
	}
	if next.AccessKeySecret == "" {
		return next, kernel.BadAuthRequest("请填写方舟素材库 SecretKey")
	}
	return next, nil
}

func applySettingLimits(next *Setting, req SettingRequest, current Setting) error {
	// 上限与有效期为 0 表示沿用当前值；负数或超出范围直接拒绝。
	if req.RealGroupLimit < 0 || req.RealGroupLimit > MaxGroupLimit || req.VirtualGroupLimit < 0 || req.VirtualGroupLimit > MaxGroupLimit {
		return kernel.BadAuthRequest(fmt.Sprintf("每人素材组上限需在 1-%d 之间", MaxGroupLimit))
	}
	if req.RealAuthorizationDays < 0 || req.RealAuthorizationDays > MaxAuthorizationDays {
		return kernel.BadAuthRequest(fmt.Sprintf("真人授权有效期需在 1-%d 天之间", MaxAuthorizationDays))
	}
	if req.RealGroupLimit == 0 {
		next.RealGroupLimit = current.RealGroupLimit
	}
	if req.VirtualGroupLimit == 0 {
		next.VirtualGroupLimit = current.VirtualGroupLimit
	}
	if req.RealAuthorizationDays == 0 {
		next.RealAuthorizationDays = current.RealAuthorizationDays
	}
	return nil
}

// PublicSettingFrom 组装管理端视图；record 为 nil 时只返回配置值。
func PublicSettingFrom(record *model.SystemSetting, value Setting) PublicSetting {
	result := PublicSetting{
		Enabled:                       value.Enabled,
		RealEnabled:                   value.RealEnabled,
		VirtualEnabled:                value.VirtualEnabled,
		RealGroupLimit:                value.RealGroupLimit,
		VirtualGroupLimit:             value.VirtualGroupLimit,
		BillingEnabled:                value.BillingEnabled,
		RealGroupPriceMicrocredits:    value.RealGroupPriceMicrocredits,
		VirtualGroupPriceMicrocredits: value.VirtualGroupPriceMicrocredits,
		RealReviewRequired:            value.RealReviewRequired,
		VirtualReviewRequired:         value.VirtualReviewRequired,
		RealAuthorizationDays:         value.RealAuthorizationDays,
		Site:                          value.Site,
		CallbackBaseURL:               value.CallbackBaseURL,
		Region:                        value.Region,
		ProjectName:                   value.ProjectName,
		AccessKeyID:                   value.AccessKeyID,
		HasAccessKeySecret:            value.AccessKeySecret != "",
	}
	if record != nil {
		result.UpdatedBy = record.UpdatedBy
		result.CreatedAt = record.CreatedAt
		result.UpdatedAt = record.UpdatedAt
	}
	return result
}

// AdminSetting 读取管理端方舟素材库配置。
func (s *Service) AdminSetting(actor *model.User) (*PublicSetting, error) {
	if err := s.host.RequireAdmin(actor); err != nil {
		return nil, err
	}
	record, value, err := s.LoadSetting()
	if err != nil {
		return nil, err
	}
	public := PublicSettingFrom(record, value)
	return &public, nil
}

// UpdateSetting 保存管理端方舟素材库配置，并在站点 / 项目 / 凭据边界变化时重置默认素材组。
func (s *Service) UpdateSetting(actor *model.User, req SettingRequest) (*PublicSetting, error) {
	if err := s.host.RequireAdmin(actor); err != nil {
		return nil, err
	}
	currentRecord, current, err := s.LoadSetting()
	if err != nil {
		return nil, err
	}
	next, err := s.SettingFromRequest(req, current)
	if err != nil {
		return nil, err
	}
	if next.Site != current.Site || next.Region != current.Region || next.ProjectName != current.ProjectName || next.AccessKeyID != current.AccessKeyID {
		// Asset groups belong to one Ark Project and credential scope. Recreate
		// lazily after either boundary changes.
		next.DefaultGroupID = ""
	} else {
		next.DefaultGroupID = current.DefaultGroupID
	}
	record := &model.SystemSetting{Key: SettingKey, UpdatedBy: actor.ID}
	if currentRecord != nil {
		record.CreatedAt = currentRecord.CreatedAt
	}
	if err := s.SaveSetting(record, next); err != nil {
		return nil, err
	}
	if err := s.host.AppendAdminAudit(actor, "ark_private_assets.update", "system_setting", SettingKey, "更新方舟素材库配置", map[string]any{
		"enabled": next.Enabled, "realEnabled": next.RealEnabled, "virtualEnabled": next.VirtualEnabled,
		"billingEnabled": next.BillingEnabled, "realGroupPriceMicrocredits": next.RealGroupPriceMicrocredits, "virtualGroupPriceMicrocredits": next.VirtualGroupPriceMicrocredits,
		"realGroupLimit": next.RealGroupLimit, "virtualGroupLimit": next.VirtualGroupLimit,
		"realReviewRequired": next.RealReviewRequired, "virtualReviewRequired": next.VirtualReviewRequired, "realAuthorizationDays": next.RealAuthorizationDays,
		"site": next.Site, "region": next.Region, "projectName": next.ProjectName,
	}); err != nil {
		return nil, err
	}
	public := PublicSettingFrom(record, next)
	return &public, nil
}
