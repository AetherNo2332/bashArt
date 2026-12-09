package ark

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"yingce/backend/internal/kernel"
)

// ErrUnavailable is stable across HTTP, task admission and worker entry points.
var ErrUnavailable = kernel.NewAppError(503, "方舟素材服务未配置或不可用")

// ErrNotFound is the Store's persistence-neutral absence contract. Adapters
// preserve the original error as a cause when translating this sentinel.
var ErrNotFound = errors.New("ark record not found")

// NewChecked builds an instance only when its persistence and host capabilities
// are complete. New remains available for pure configuration transformations.
func NewChecked(store Store, host *Host) (*Service, error) {
	svc := New(store, host)
	if err := svc.Ready(); err != nil {
		return nil, err
	}
	return svc, nil
}

// Ready rejects missing dependencies before any stateful operation. In
// particular a typed nil Store must not pass the interface nil check.
func (s *Service) Ready() error {
	if s == nil || NilPort(s.store) || s.host == nil {
		return ErrUnavailable
	}
	host := reflect.ValueOf(*s.host)
	for index := 0; index < host.NumField(); index++ {
		if host.Field(index).IsNil() {
			return kernel.WrapAppError(503, "方舟素材服务未配置或不可用", fmt.Errorf("ark host capability %s is missing: %w", host.Type().Field(index).Name, ErrUnavailable))
		}
	}
	return nil
}

// NilPort recognizes both unregistered interfaces and typed nil adapters.
func NilPort(port any) bool {
	if port == nil {
		return true
	}
	value := reflect.ValueOf(port)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// MaintenanceLoop is scheduled by the composition root's existing worker. The
// runtime owns no process goroutine and observes the worker's drain context.
func (s *Service) MaintenanceLoop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil || s.Ready() != nil {
			return
		}
		s.RunMaintenance(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func NormalizePage(page, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}
