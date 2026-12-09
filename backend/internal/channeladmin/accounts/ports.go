package accounts

import (
	"encoding/json"
	"errors"
	"reflect"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type CreateAdminUserRequest = channeladmin.CreateAdminUserRequest
type UpdateUserRequest = channeladmin.UpdateUserRequest
type BulkDisableUsersRequest = channeladmin.BulkDisableUsersRequest
type BulkDisableUsersResult = channeladmin.BulkDisableUsersResult
type AdminListQuery = channeladmin.AdminListQuery
type AdminUser = channeladmin.AdminUser
type AdminUserPage = channeladmin.AdminUserPage
type AdminReferenceData = channeladmin.AdminReferenceData
type AdminUserReference = channeladmin.AdminUserReference
type AdminChannelReference = channeladmin.AdminChannelReference

var ErrNotFound = errors.New("admin user not found")
var ErrBulkUserNotFound = errors.New("bulk user not found")
var ErrBulkCurrentAdmin = errors.New("bulk current admin")
var ErrBulkLastActiveAdmin = errors.New("bulk last active admin")
var ErrUnavailable = kernel.NewAppError(503, "用户管理服务未配置")

type CreditTotal struct {
	UserID                                      string
	RechargedMicrocredits, ConsumedMicrocredits int64
}
type ChannelReference struct {
	ChannelID, ModelKey, DisplayName string
	Enabled                          bool
}
type Store interface {
	AdminUsers(string, model.UserRole, model.UserStatus, string, int, int) ([]model.User, int64, error)
	CreditAccounts([]string) ([]model.CreditAccount, error)
	UserCreditTotals([]string) ([]CreditTotal, error)
	AdminUserReferences() ([]model.User, error)
	AdminSystemChannelReferences() ([]model.ModelChannel, error)
	ChannelModelReferences([]string) ([]ChannelReference, error)
	User(string) (*model.User, error)
	UserByUsername(string) (*model.User, error)
	UserByEmail(string) (*model.User, error)
	CreateUser(*model.User) error
	SaveUser(*model.User) error
	CreditAccount(string) (*model.CreditAccount, error)
	ActiveAdminCountExcluding(string) (int64, error)
	DeleteUserAuthSessions(string) error
	DeleteUserTaskTextDeltas(string) error
	BulkDisableUsers(string, []string, []model.AdminAuditEvent, time.Time) ([]model.User, error)
}
type CreditPort interface{ EnsureSignupBonus(string) error }
type GroupPort interface {
	RequireExistingUserGroup(string) (string, error)
	NormalizeUserGroupCode(string) string
}
type AuditPort interface {
	AppendAdminAudit(*model.User, string, string, string, string, json.RawMessage) error
}
type Options struct {
	Store   Store
	Credits CreditPort
	Groups  GroupPort
	Audit   AuditPort
}
type Service struct {
	repo Store
	deps Options
}

func New(deps Options) (*Service, error) {
	s := &Service{repo: deps.Store, deps: deps}
	return s, s.ready()
}
func nilPort(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
func (s *Service) ready() error {
	if s == nil {
		return ErrUnavailable
	}
	for _, port := range []any{s.repo, s.deps.Credits, s.deps.Groups, s.deps.Audit} {
		if nilPort(port) {
			return ErrUnavailable
		}
	}
	return nil
}
func (s *Service) authorize(actor *model.User) error {
	if err := channeladmin.RequireAdmin(actor); err != nil {
		return err
	}
	return s.ready()
}
