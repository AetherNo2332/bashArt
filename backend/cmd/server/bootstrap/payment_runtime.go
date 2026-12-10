package bootstrap

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
)

type paymentStore struct{ repo *repository.Repository }

var _ payment.StoreTxPort = (*paymentStore)(nil)

// newPaymentRuntime constructs once; workers start only through main's lifecycle.
func newPaymentRuntime(repo *repository.Repository, deps payment.AppDeps) (*payment.AppService, error) {
	if repo == nil {
		return nil, kernel.WrapAppError(503, "支付存储尚未配置", payment.ErrStoreUnavailable)
	}
	deps.Store = &paymentStore{repo: repo}
	deps.ExportError = paymentExportError
	return payment.NewAppService(deps)
}

type paymentMappedError struct {
	cause  error
	target error
}

func (e *paymentMappedError) Error() string        { return e.cause.Error() }
func (e *paymentMappedError) Unwrap() error        { return e.cause }
func (e *paymentMappedError) Is(target error) bool { return target == e.target }

func paymentStoreError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return &paymentMappedError{cause: err, target: payment.ErrNotFound}
	case errors.Is(err, repository.ErrPaymentEvidenceMismatch):
		return &paymentMappedError{cause: err, target: payment.ErrEvidenceMismatch}
	case errors.Is(err, repository.ErrPaymentOrderStateConflict):
		return &paymentMappedError{cause: err, target: payment.ErrOrderStateConflict}
	case errors.Is(err, repository.ErrPaymentTradeNoConflict):
		return &paymentMappedError{cause: err, target: payment.ErrTradeNoConflict}
	case errors.Is(err, repository.ErrPaymentCreditOverflow):
		return &paymentMappedError{cause: err, target: payment.ErrCreditOverflow}
	case errors.Is(err, repository.ErrTopupUnavailable):
		return &paymentMappedError{cause: err, target: payment.ErrTopupUnavailable}
	case errors.Is(err, repository.ErrPaymentReconciliationRunning):
		return &paymentMappedError{cause: err, target: payment.ErrReconciliationRunning}
	default:
		return err
	}
}

func (s *paymentStore) CompletePaymentOrder(arg0 string, arg1 string, arg2 payment.Evidence) (*model.PaymentOrder, bool, error) {
	value0, value1, err := s.repo.CompletePaymentOrder(arg0, arg1, repository.PaymentEvidence{ProviderTradeNo: arg2.ProviderTradeNo, ProviderStatus: arg2.ProviderStatus, AmountFen: arg2.AmountFen, Currency: arg2.Currency, PaidAt: arg2.PaidAt})
	return value0, value1, paymentStoreError(err)
}

func (s *paymentStore) PaymentOrder(arg0 string) (*model.PaymentOrder, error) {
	value0, err := s.repo.PaymentOrder(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) PaymentOrderByMerchant(arg0 string, arg1 string) (*model.PaymentOrder, error) {
	value0, err := s.repo.PaymentOrderByMerchant(arg0, arg1)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) MarkPaymentOrderClosed(arg0 string, arg1 string) error {
	return paymentStoreError(s.repo.MarkPaymentOrderClosed(arg0, arg1))
}

func (s *paymentStore) RecordPaymentQuery(arg0 string, arg1 string) error {
	return paymentStoreError(s.repo.RecordPaymentQuery(arg0, arg1))
}

func (s *paymentStore) TopupProduct(arg0 string) (*model.TopupProduct, error) {
	value0, err := s.repo.TopupProduct(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) ActivePaymentOrderCount(arg0 string) (int64, error) {
	value0, err := s.repo.ActivePaymentOrderCount(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) PaymentProviderConfig(arg0 string) (*model.PaymentProviderConfig, error) {
	value0, err := s.repo.PaymentProviderConfig(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) SaveVerifiedPaymentNotification(arg0 *model.PaymentNotification) (bool, error) {
	value0, err := s.repo.SaveVerifiedPaymentNotification(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) CompletePaymentNotification(arg0 string) error {
	return paymentStoreError(s.repo.CompletePaymentNotification(arg0))
}

func (s *paymentStore) RetryPaymentNotification(arg0 string, arg1 string, arg2 time.Time) error {
	return paymentStoreError(s.repo.RetryPaymentNotification(arg0, arg1, arg2))
}

func (s *paymentStore) SystemSetting(arg0 string) (*model.SystemSetting, error) {
	value0, err := s.repo.SystemSetting(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) SaveSystemSetting(arg0 *model.SystemSetting) error {
	return paymentStoreError(s.repo.SaveSystemSetting(arg0))
}

func (s *paymentStore) LatestPaymentProviderConfig(arg0 string) (*model.PaymentProviderConfig, error) {
	value0, err := s.repo.LatestPaymentProviderConfig(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) PaymentOrderCountForProvider(arg0 string) (int64, error) {
	value0, err := s.repo.PaymentOrderCountForProvider(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) CreatePaymentProviderConfig(arg0 *model.PaymentProviderConfig) error {
	return paymentStoreError(s.repo.CreatePaymentProviderConfig(arg0))
}

func (s *paymentStore) PaymentOrders(arg0 context.Context, arg1 payment.OrderFilter, arg2 int) ([]model.PaymentOrder, map[string]model.User, error) {
	value0, value1, err := s.repo.WithContext(arg0).ExportPaymentOrders(repository.PaymentOrderFilter{Status: arg1.Status, Keyword: arg1.Keyword, ProviderID: arg1.ProviderID, TimeField: arg1.TimeField, From: arg1.From, Until: arg1.Until}, arg2)
	return value0, value1, paymentStoreError(err)
}

func (s *paymentStore) ReconciliationRuns(arg0 context.Context, arg1 payment.ReconciliationFilter, arg2 int) ([]model.PaymentReconciliationRun, error) {
	value0, err := s.repo.WithContext(arg0).ExportPaymentReconciliations(repository.PaymentReconciliationFilter{ProviderID: arg1.ProviderID, Status: arg1.Status, From: arg1.From, To: arg1.To}, arg2)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) ReconciliationItems(arg0 context.Context, arg1 string, arg2 string, arg3 int) (model.PaymentReconciliationRun, []model.PaymentReconciliationItem, error) {
	value0, value1, err := s.repo.WithContext(arg0).ExportPaymentReconciliationItems(arg1, arg2, arg3)
	return value0, value1, paymentStoreError(err)
}

func (s *paymentStore) TopupProducts(arg0 bool) ([]model.TopupProduct, error) {
	value0, err := s.repo.TopupProducts(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) CreateTopupProduct(arg0 *model.TopupProduct) error {
	return paymentStoreError(s.repo.CreateTopupProduct(arg0))
}

func (s *paymentStore) UpdateTopupProduct(arg0 string, arg1 func(*model.TopupProduct) (*model.TopupProduct, error)) error {
	return paymentStoreError(s.repo.UpdateTopupProduct(arg0, arg1))
}

func (s *paymentStore) PaymentOrderByIdempotency(arg0 string, arg1 string) (*model.PaymentOrder, error) {
	value0, err := s.repo.PaymentOrderByIdempotency(arg0, arg1)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) PaymentOrderForUser(arg0 string, arg1 string) (*model.PaymentOrder, error) {
	value0, err := s.repo.PaymentOrderForUser(arg0, arg1)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) CreatePaymentOrderWithProductReservation(arg0 *model.PaymentOrder) (*model.PaymentOrder, bool, error) {
	value0, value1, err := s.repo.CreatePaymentOrderWithProductReservation(arg0)
	return value0, value1, paymentStoreError(err)
}

func (s *paymentStore) SetPaymentOrderCheckout(arg0 string, arg1 string, arg2 string, arg3 time.Time) error {
	return paymentStoreError(s.repo.SetPaymentOrderCheckout(arg0, arg1, arg2, arg3))
}

func (s *paymentStore) SetPaymentOrderCreateFailure(arg0 string, arg1 string) error {
	return paymentStoreError(s.repo.SetPaymentOrderCreateFailure(arg0, arg1))
}

func (s *paymentStore) AdminPaymentOrders(arg0 payment.OrderFilter, arg1 int, arg2 int) ([]model.PaymentOrder, int64, error) {
	value0, value1, err := s.repo.AdminPaymentOrders(repository.PaymentOrderFilter{Status: arg0.Status, Keyword: arg0.Keyword, ProviderID: arg0.ProviderID, TimeField: arg0.TimeField, From: arg0.From, Until: arg0.Until}, arg1, arg2)
	return value0, value1, paymentStoreError(err)
}

func (s *paymentStore) UsersByIDs(arg0 []string) (map[string]model.User, error) {
	value0, err := s.repo.UsersByIDs(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) PendingPaymentNotifications(arg0 int) ([]model.PaymentNotification, error) {
	value0, err := s.repo.PendingPaymentNotifications(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) ClaimExpiredPaymentOrders(arg0 int) ([]model.PaymentOrder, error) {
	value0, err := s.repo.ClaimExpiredPaymentOrders(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) RestoreClosingPaymentOrder(arg0 string, arg1 string) error {
	return paymentStoreError(s.repo.RestoreClosingPaymentOrder(arg0, arg1))
}

func (s *paymentStore) PaymentOrdersNeedingQuery(arg0 time.Time, arg1 int) ([]model.PaymentOrder, error) {
	value0, err := s.repo.PaymentOrdersNeedingQuery(arg0, arg1)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) BeginPaymentReconciliation(arg0 *model.PaymentReconciliationRun) (*model.PaymentReconciliationRun, bool, error) {
	value0, value1, err := s.repo.BeginPaymentReconciliation(arg0)
	return value0, value1, paymentStoreError(err)
}

func (s *paymentStore) CompletePaymentReconciliation(arg0 string, arg1 []model.PaymentReconciliationItem, arg2 int, arg3 int, arg4 int) error {
	return paymentStoreError(s.repo.CompletePaymentReconciliation(arg0, arg1, arg2, arg3, arg4))
}

func (s *paymentStore) FailPaymentReconciliation(arg0 string, arg1 string) error {
	return paymentStoreError(s.repo.FailPaymentReconciliation(arg0, arg1))
}

func (s *paymentStore) PaymentReconciliationRun(arg0 string) (*model.PaymentReconciliationRun, error) {
	value0, err := s.repo.PaymentReconciliationRun(arg0)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) PaymentReconciliationRunByDate(arg0 string, arg1 string) (*model.PaymentReconciliationRun, error) {
	value0, err := s.repo.PaymentReconciliationRunByDate(arg0, arg1)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) AdminPaymentReconciliationRuns(arg0 payment.ReconciliationFilter, arg1 int, arg2 int) ([]model.PaymentReconciliationRun, int64, error) {
	value0, value1, err := s.repo.AdminPaymentReconciliationRuns(repository.PaymentReconciliationFilter{ProviderID: arg0.ProviderID, Status: arg0.Status, From: arg0.From, To: arg0.To}, arg1, arg2)
	return value0, value1, paymentStoreError(err)
}

func (s *paymentStore) PaymentReconciliationItems(arg0 string, arg1 string, arg2 int, arg3 int) ([]model.PaymentReconciliationItem, int64, error) {
	value0, value1, err := s.repo.PaymentReconciliationItems(arg0, arg1, arg2, arg3)
	return value0, value1, paymentStoreError(err)
}

func (s *paymentStore) CreditedPaymentOrdersBetween(arg0 string, arg1 time.Time, arg2 time.Time) ([]model.PaymentOrder, error) {
	value0, err := s.repo.CreditedPaymentOrdersBetween(arg0, arg1, arg2)
	return value0, paymentStoreError(err)
}

func (s *paymentStore) UnresolvedPaymentOrderCandidateCountOverlapping(arg0 string, arg1 time.Time, arg2 time.Time) (int64, error) {
	value0, err := s.repo.UnresolvedPaymentOrderCandidateCountOverlapping(arg0, arg1, arg2)
	return value0, paymentStoreError(err)
}

// Preserve legacy errors.Is at external consumers; domain logic uses its own sentinels.
func paymentExportError(err error) error {
	var appErr *kernel.AppError
	if err == nil || errors.As(err, &appErr) {
		return err
	}
	switch {
	case errors.Is(err, payment.ErrEvidenceMismatch):
		if errors.Is(err, repository.ErrPaymentEvidenceMismatch) {
			return err
		}
		return &paymentMappedError{cause: err, target: repository.ErrPaymentEvidenceMismatch}
	case errors.Is(err, payment.ErrOrderStateConflict):
		if errors.Is(err, repository.ErrPaymentOrderStateConflict) {
			return err
		}
		return &paymentMappedError{cause: err, target: repository.ErrPaymentOrderStateConflict}
	case errors.Is(err, payment.ErrTradeNoConflict):
		if errors.Is(err, repository.ErrPaymentTradeNoConflict) {
			return err
		}
		return &paymentMappedError{cause: err, target: repository.ErrPaymentTradeNoConflict}
	case errors.Is(err, payment.ErrCreditOverflow):
		if errors.Is(err, repository.ErrPaymentCreditOverflow) {
			return err
		}
		return &paymentMappedError{cause: err, target: repository.ErrPaymentCreditOverflow}
	default:
		return err
	}
}
