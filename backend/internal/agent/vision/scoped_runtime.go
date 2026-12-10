package vision

import (
	"reflect"
	"yingce/backend/internal/generation"
)

type ScopeKeys interface {
	ScopeKeys(string, string, string) (map[string]bool, error)
}
type ScopedRuntime struct {
	store ScopedStore
	scope ScopeKeys
}

func NewScopedRuntime(store ScopedStore, scope ScopeKeys) *ScopedRuntime {
	return &ScopedRuntime{store: store, scope: scope}
}
func nilScopedPort(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Interface, reflect.Map, reflect.Chan, reflect.Slice:
		return r.IsNil()
	}
	return false
}
func (s *ScopedRuntime) Ready() error {
	if s == nil || nilScopedPort(s.store) || nilScopedPort(s.scope) {
		return ErrScopedUnavailable
	}
	return nil
}
func (s *ScopedRuntime) Keys(userID, business, id string) (map[string]bool, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.scope.ScopeKeys(userID, business, id)
}
func (s *ScopedRuntime) References(userID string, keys []string, authorized map[string]bool, limits ImageLimits) ([]generation.Media, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return ResolveScopedImages(s.store, userID, keys, authorized, limits)
}
