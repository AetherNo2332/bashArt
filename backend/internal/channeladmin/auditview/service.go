package auditview

import (
	"encoding/json"
	"reflect"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type ChannelAdminPort interface {
	AdminUserDetail(*model.User, string) (json.RawMessage, error)
	AdminUserLedger(*model.User, string, string, int, int) (*channeladmin.WalletSummary, error)
	AdminUserTasks(*model.User, string, int, int) (json.RawMessage, error)
	AdminUserAuditEvents(*model.User, string, int, int) (json.RawMessage, error)
}
type Service struct{ port ChannelAdminPort }

func New(port ChannelAdminPort) (*Service, error) { s := &Service{port: port}; return s, s.ready() }
func (s *Service) ready() error {
	if s == nil || s.port == nil {
		return kernel.NewAppError(503, "管理审计服务未配置")
	}
	v := reflect.ValueOf(s.port)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		if v.IsNil() {
			return kernel.NewAppError(503, "管理审计服务未配置")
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
func (s *Service) AdminUserDetail(actor *model.User, id string) (json.RawMessage, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	return s.port.AdminUserDetail(actor, id)
}
func (s *Service) AdminUserLedger(actor *model.User, id, kind string, page, limit int) (*channeladmin.WalletSummary, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	return s.port.AdminUserLedger(actor, id, kind, page, limit)
}
func (s *Service) AdminUserTasks(actor *model.User, id string, page, limit int) (json.RawMessage, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	return s.port.AdminUserTasks(actor, id, page, limit)
}
func (s *Service) AdminUserAuditEvents(actor *model.User, id string, page, limit int) (json.RawMessage, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	return s.port.AdminUserAuditEvents(actor, id, page, limit)
}
