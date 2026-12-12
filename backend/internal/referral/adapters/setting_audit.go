// Package adapters binds referral setting audits to an explicit administrator
// audit owner resolved per call.
package adapters

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/referral"
)

// AdminAudit is the narrow audit port owned by the channel administrator.
type AdminAudit interface {
	AppendAdminAudit(*model.User, string, string, string, string, any) error
}

type SettingAudit struct{ resolve func() AdminAudit }

var _ referral.SettingAuditor = SettingAudit{}

// NewSettingAudit returns an auditor that resolves the audit owner per call.
func NewSettingAudit(resolve func() AdminAudit) SettingAudit { return SettingAudit{resolve: resolve} }

func (a SettingAudit) SettingUpdated(actor *model.User, setting referral.ReferralSetting) error {
	if a.resolve == nil {
		return kernel.NewAppError(503, "推广设置审计不可用")
	}
	audit := a.resolve()
	if audit == nil {
		return kernel.NewAppError(503, "推广设置审计不可用")
	}
	return audit.AppendAdminAudit(actor, "referral.setting.update", "setting", "referral", "更新推广中心设置", setting)
}
