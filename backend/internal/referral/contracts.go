package referral

import (
	"errors"
	"reflect"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrNotFound = errors.New("referral record not found")
var ErrCodeTaken = errors.New("referral code taken")

type Stats struct {
	InviteeCount           int64 `json:"inviteeCount"`
	PaidInviteeCount       int64 `json:"paidInviteeCount"`
	CommissionCount        int64 `json:"commissionCount"`
	OrderAmountFen         int64 `json:"orderAmountFen"`
	CommissionMicrocredits int64 `json:"commissionMicrocredits"`
}
type InviteeRow struct {
	UserID      string
	Username    string
	DisplayName string
	CreatedAt   time.Time
}
type CommissionRow struct {
	model.ReferralCommission
	InviterUsername    string
	InviterDisplayName string
	InviteeUsername    string
	InviteeDisplayName string
}
type SettingStore interface {
	SystemSetting(string) (*model.SystemSetting, error)
	SaveSystemSetting(*model.SystemSetting) error
}
type ProfileStore interface {
	User(string) (*model.User, error)
	ReferralProfileByUser(string) (*model.ReferralProfile, error)
	ReferralProfileByCode(string) (*model.ReferralProfile, error)
	CreateReferralProfile(*model.ReferralProfile) (*model.ReferralProfile, error)
	CreateReferralBinding(*model.ReferralBinding) (bool, error)
	ReferralBindingByInvitee(string) (*model.ReferralBinding, error)
}
type CommissionStore interface {
	ReferralStats(string) (Stats, error)
	ReferralInvitees(string, int, int) ([]InviteeRow, int64, error)
	ReferralCommissions(string, int, int) ([]CommissionRow, int64, error)
	GrantReferralCommission(*model.ReferralCommission, string) (bool, error)
}
type Store interface {
	SettingStore
	ProfileStore
	CommissionStore
}
type SettingAuditor interface {
	SettingUpdated(*model.User, ReferralSetting) error
}
type Service struct {
	store Store
	audit SettingAuditor
}

func New(store Store, audit SettingAuditor) *Service {
	if missingDependency(store) {
		store = nil
	}
	if missingDependency(audit) {
		audit = nil
	}
	return &Service{store: store, audit: audit}
}
func (s *Service) ready() error {
	if s == nil || missingDependency(s.store) {
		return kernel.NewAppError(503, "推广服务不可用")
	}
	return nil
}
func (s *Service) requireAdmin(actor *model.User) error {
	if err := channeladmin.RequireAdmin(actor); err != nil {
		return err
	}
	return s.ready()
}
func normalizeAdminPage(page, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}

const CodeLength = referralCodeLength

// missingDependency detects a nil interface and a typed nil without calling it.
func missingDependency(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
