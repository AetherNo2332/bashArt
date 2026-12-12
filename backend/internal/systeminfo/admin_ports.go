package systeminfo

import (
	"context"
	"encoding/json"
	"reflect"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type AdminCacheClearRequest struct {
	Scope string `json:"scope"`
}

type AdminCacheClearGroupResult struct {
	ID          string `json:"id"`
	DeletedKeys int64  `json:"deletedKeys"`
}

type AdminCacheClearResult struct {
	Scope         string                       `json:"scope"`
	DeletedKeys   int64                        `json:"deletedKeys"`
	MemoryEntries int                          `json:"memoryEntries"`
	Groups        []AdminCacheClearGroupResult `json:"groups"`
	ClearedAt     time.Time                    `json:"clearedAt"`
}

type CacheDefinition struct {
	ID, Label, Pattern string
}

var cacheDefinitions = []CacheDefinition{
	{ID: "rateLimits", Label: "请求频控", Pattern: "canvas:rate:*"},
	{ID: "circuitFailures", Label: "渠道失败计数", Pattern: "canvas:circuit:failures:*"},
	{ID: "circuitOpen", Label: "渠道熔断状态", Pattern: "canvas:circuit:open:*"},
	{ID: "routeHealth", Label: "线路临时禁用", Pattern: "canvas:logical-route-health:*"},
}

// CacheDefinitions returns a copy; only these safe ephemeral keys can be deleted.
func CacheDefinitions() []CacheDefinition { return append([]CacheDefinition(nil), cacheDefinitions...) }

type Store interface {
	DatabaseRuntimeStats(context.Context) (DatabaseRuntimeStats, error)
}
type CoordinatorPort interface {
	Snapshot(context.Context) SystemPerformanceRedis
	ClearRuntime(context.Context) ([]AdminCacheClearGroupResult, error)
}
type RuntimePorts struct {
	Validate    func() error
	ActiveTasks func() int64
	ClearCaches func() int
}
type AuditPort interface {
	AppendAdminAudit(*model.User, string, string, string, string, json.RawMessage) error
}
type AdminOptions struct {
	Store       Store
	Coordinator CoordinatorPort
	Runtime     RuntimePorts
	Audit       AuditPort
	DataDir     string
}
type AdminService struct{ deps AdminOptions }

func nilAdminPort(value any) bool {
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
func NewAdminService(deps AdminOptions) (*AdminService, error) {
	s := &AdminService{deps: deps}
	return s, s.ready()
}
func (s *AdminService) ready() error {
	if s == nil {
		return kernel.NewAppError(503, "系统性能服务未配置")
	}
	for _, port := range []any{s.deps.Store, s.deps.Coordinator, s.deps.Runtime.Validate, s.deps.Runtime.ActiveTasks, s.deps.Runtime.ClearCaches, s.deps.Audit} {
		if nilAdminPort(port) {
			return kernel.NewAppError(503, "系统性能服务未配置")
		}
	}
	return nil
}
func (s *AdminService) authorize(actor *model.User) error {
	if err := channeladmin.RequireAdmin(actor); err != nil {
		return err
	}
	return s.ready()
}
