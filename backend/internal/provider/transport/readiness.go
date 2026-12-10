package transport

import (
	"reflect"
	"yingce/backend/internal/generation"
)

func missing(value any) bool {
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
func (s *ConfigResolver) Ready() error {
	if s == nil || missing(s.Store) || s.Normalize == nil {
		return generation.ErrExecutionUnavailable
	}
	return nil
}
func (s *MediaHydrator) Ready() error {
	if s == nil || missing(s.Store) || missing(s.Source) {
		return generation.ErrExecutionUnavailable
	}
	return nil
}
func (s *StyleApplication) Ready() error {
	if s == nil || missing(s.Store) {
		return generation.ErrExecutionUnavailable
	}
	return nil
}
