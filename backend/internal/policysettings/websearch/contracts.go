package websearch

import (
	"reflect"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrUnavailable = kernel.NewAppError(503, "联网搜索配置服务未配置")

type Store interface {
	SystemSettingOptional(string) (*model.SystemSetting, error)
	SaveAgentWebSearchSetting(*model.SystemSetting, string) error
}
type SecretPort interface{ EncryptSettingSecret(string) (string, error) }
type Service struct {
	store        Store
	secrets      SecretPort
	requireAdmin func(*model.User) error
}

func New(store Store, secrets SecretPort, requireAdmin func(*model.User) error) (*Service, error) {
	s := &Service{store: store, secrets: secrets, requireAdmin: requireAdmin}
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s, nil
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
	for _, v := range []any{s.store, s.secrets, s.requireAdmin} {
		if nilPort(v) {
			return ErrUnavailable
		}
	}
	return nil
}
