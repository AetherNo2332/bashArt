package bootstrap

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/paymentstore"
)

// The store, persistence error mapping and sentinel export live in
// repository/paymentstore; these aliases keep the existing bootstrap tests and
// callers on the same reviewed contract.
var (
	paymentStoreError  = paymentstore.MapError
	paymentExportError = paymentstore.ExportError
)

// newPaymentRuntime constructs once; workers start only through main's lifecycle.
// The deps carry the explicit owners: plugin registry, storage, referral,
// billing, worker and audit.
func newPaymentRuntime(repo *repository.Repository, deps payment.AppDeps) (*payment.AppService, error) {
	if repo == nil {
		return nil, kernel.WrapAppError(503, "支付存储尚未配置", payment.ErrStoreUnavailable)
	}
	deps.Store = paymentstore.New(repo)
	deps.ExportError = paymentstore.ExportError
	return payment.NewAppService(deps)
}
