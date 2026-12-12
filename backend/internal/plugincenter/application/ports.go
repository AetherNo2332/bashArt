package application

import (
	"encoding/json"
	"errors"
	"reflect"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/plugincenter"
)

var ErrUnavailable = errors.New("plugin application unavailable")

type Store interface {
	PluginPlatformState(string) (*model.PluginPlatformState, error)
	UserPluginState(string, string) (*model.UserPluginState, error)
	SaveUserPluginState(*model.UserPluginState) error
	SavePluginPlatformState(*model.PluginPlatformState) error
	EnabledPluginUserCounts() ([]UserCount, error)
	DeleteUserPluginStates(string) error
	DeletePluginPlatformState(string) error
	ActivePaymentOrderCountForPlugin(string, string) (int64, error)
}
type UserCount struct {
	PluginID string
	Count    int64
}
type Dependencies struct {
	Runtime            *plugincenter.Runtime
	Store              Store
	RequireAdmin       func(*model.User) error
	FeatureEnabled     func() (bool, error)
	InvalidateCatalog  func()
	SetPaymentRegistry func(*payment.Registry)
	AppendAudit        func(*model.User, string, string, string, string, json.RawMessage) error
}
type Service struct {
	runtime            *plugincenter.Runtime
	store              Store
	requireAdmin       func(*model.User) error
	featureEnabled     func() (bool, error)
	invalidateCatalog  func()
	setPaymentRegistry func(*payment.Registry)
	audit              func(*model.User, string, string, string, string, json.RawMessage) error
}

func missing(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return r.IsNil()
	}
	return false
}
func New(d Dependencies) (*Service, error) {
	if d.Runtime == nil || missing(d.Store) || d.RequireAdmin == nil || d.FeatureEnabled == nil || d.InvalidateCatalog == nil || d.SetPaymentRegistry == nil || d.AppendAudit == nil {
		return nil, ErrUnavailable
	}
	return &Service{runtime: d.Runtime, store: d.Store, requireAdmin: d.RequireAdmin, featureEnabled: d.FeatureEnabled, invalidateCatalog: d.InvalidateCatalog, setPaymentRegistry: d.SetPaymentRegistry, audit: d.AppendAudit}, nil
}
func (s *Service) ready() error {
	if s == nil || s.runtime == nil || missing(s.store) {
		return ErrUnavailable
	}
	return nil
}
func (s *Service) appendAdminAudit(actor *model.User, action, kind, id, summary string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.audit(actor, action, kind, id, summary, raw)
}
