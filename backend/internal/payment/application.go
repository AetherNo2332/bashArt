package payment

import (
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrNotFound = errors.New("payment record not found")
var ErrStoreUnavailable = errors.New("payment dependencies unavailable")
var ErrTopupUnavailable = errors.New("充值商品当前不可购买")
var ErrTradeNoConflict = errors.New("该支付流水号已被使用")
var ErrCreditOverflow = errors.New("积分余额超出上限，无法入账")

// AppService is the long-lived payment application. Its public methods are
// promoted by the app facade; cmd owns construction and worker lifecycle.
type AppService struct {
	store      StoreTxPort
	deps       AppDeps
	registryMu sync.RWMutex
	registry   *Registry
	workerOnce sync.Once
}

func NewAppService(deps AppDeps) (*AppService, error) {
	if nilPaymentStore(deps.Store) || deps.RequireAdmin == nil || deps.AppendAudit == nil || deps.CreditsEnabled == nil || deps.RequireCredits == nil || deps.Encrypt == nil || deps.Decrypt == nil || deps.PluginState == nil || deps.PluginManifest == nil || deps.AfterStorageGranted == nil || deps.ReferralCommission == nil || deps.StartWorker == nil {
		return nil, kernel.WrapAppError(503, "支付服务尚未配置", ErrStoreUnavailable)
	}
	return &AppService{store: deps.Store, deps: deps, registry: deps.Registry}, nil
}

func nilPaymentStore(store StoreTxPort) bool {
	if store == nil {
		return true
	}
	value := reflect.ValueOf(store)
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return value.IsNil()
	}
	return false
}

// SetRegistry atomically replaces an immutable provider snapshot; nil is empty.
func (s *AppService) SetRegistry(registry *Registry) {
	if s == nil {
		return
	}
	s.registryMu.Lock()
	s.registry = registry
	s.registryMu.Unlock()
}
func (s *AppService) RegistrySnapshot() *Registry {
	if s == nil {
		return nil
	}
	s.registryMu.RLock()
	defer s.registryMu.RUnlock()
	return s.registry
}
func (s *AppService) ready() error {
	if s == nil || nilPaymentStore(s.store) {
		return kernel.WrapAppError(503, "支付服务尚未配置", ErrStoreUnavailable)
	}
	return nil
}
func (s *AppService) mapPaymentError(err error) error {
	if s.deps.ExportError != nil {
		return s.deps.ExportError(err)
	}
	return err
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

func (s *AppService) appendAdminAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	return s.deps.AppendAudit(actor, AuditRecord{Action: action, TargetType: targetType, TargetID: targetID, Summary: summary, Metadata: raw})
}
