package recording

import (
	"errors"
	"reflect"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

var ErrNotFound = errors.New("API call root not found")
var ErrUnavailable = kernel.NewAppError(503, "调用日志服务未配置")

type Store interface {
	UpdateBillingProviderRequestID(string, string) error
	UpdateTaskProviderState(string, string, string, *time.Time) error
	AsyncMediaAPICallRoot(model.ApiCallLog) (*model.ApiCallLog, error)
	SaveLog(*model.ApiCallLog) error
	ApiCallLogs(string, bool, int) ([]model.ApiCallLog, error)
}
type TerminalFailure struct {
	Status  protocol.Status
	Message string
}
type Options struct {
	Store             Store
	EstimateCallCost  func(*model.ApiCallLog)
	SaveWithinQuota   func(model.ApiCallLog) error
	VideoPollInterval time.Duration
}
type Service struct {
	repo Store
	deps Options
}

func New(deps Options) (*Service, error) {
	s := &Service{repo: deps.Store, deps: deps}
	return s, s.ready()
}
func nilPort(v any) bool {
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
func (s *Service) ready() error {
	if s == nil {
		return ErrUnavailable
	}
	if nilPort(s.repo) || s.deps.EstimateCallCost == nil || s.deps.SaveWithinQuota == nil || s.deps.VideoPollInterval <= 0 {
		return ErrUnavailable
	}
	return nil
}
