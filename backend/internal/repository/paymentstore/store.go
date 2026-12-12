// Package paymentstore adapts repository payment persistence to the payment
// application store port. It owns the persistence error mapping so the payment
// capability never imports repository or gorm.
package paymentstore

import (
	"context"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
)

// Store implements payment.StoreTxPort on top of one repository handle. The
// handle may be root or transaction scoped; callers own that choice.
type Store struct{ repo *repository.Repository }

var _ payment.StoreTxPort = (*Store)(nil)

// New returns a store over repo, which must be non-nil.
func New(repo *repository.Repository) *Store { return &Store{repo: repo} }

func (s *Store) CompletePaymentOrder(arg0 string, arg1 string, arg2 payment.Evidence) (*model.PaymentOrder, bool, error) {
	value0, value1, err := s.repo.CompletePaymentOrder(arg0, arg1, repository.PaymentEvidence{ProviderTradeNo: arg2.ProviderTradeNo, ProviderStatus: arg2.ProviderStatus, AmountFen: arg2.AmountFen, Currency: arg2.Currency, PaidAt: arg2.PaidAt})
	return value0, value1, MapError(err)
}

func (s *Store) PaymentOrder(arg0 string) (*model.PaymentOrder, error) {
	value0, err := s.repo.PaymentOrder(arg0)
	return value0, MapError(err)
}

func (s *Store) PaymentOrderByMerchant(arg0 string, arg1 string) (*model.PaymentOrder, error) {
	value0, err := s.repo.PaymentOrderByMerchant(arg0, arg1)
	return value0, MapError(err)
}

func (s *Store) MarkPaymentOrderClosed(arg0 string, arg1 string) error {
	return MapError(s.repo.MarkPaymentOrderClosed(arg0, arg1))
}

func (s *Store) RecordPaymentQuery(arg0 string, arg1 string) error {
	return MapError(s.repo.RecordPaymentQuery(arg0, arg1))
}

func (s *Store) TopupProduct(arg0 string) (*model.TopupProduct, error) {
	value0, err := s.repo.TopupProduct(arg0)
	return value0, MapError(err)
}

func (s *Store) ActivePaymentOrderCount(arg0 string) (int64, error) {
	value0, err := s.repo.ActivePaymentOrderCount(arg0)
	return value0, MapError(err)
}

func (s *Store) PaymentProviderConfig(arg0 string) (*model.PaymentProviderConfig, error) {
	value0, err := s.repo.PaymentProviderConfig(arg0)
	return value0, MapError(err)
}

func (s *Store) SaveVerifiedPaymentNotification(arg0 *model.PaymentNotification) (bool, error) {
	value0, err := s.repo.SaveVerifiedPaymentNotification(arg0)
	return value0, MapError(err)
}

func (s *Store) CompletePaymentNotification(arg0 string) error {
	return MapError(s.repo.CompletePaymentNotification(arg0))
}

func (s *Store) RetryPaymentNotification(arg0 string, arg1 string, arg2 time.Time) error {
	return MapError(s.repo.RetryPaymentNotification(arg0, arg1, arg2))
}

func (s *Store) SystemSetting(arg0 string) (*model.SystemSetting, error) {
	value0, err := s.repo.SystemSetting(arg0)
	return value0, MapError(err)
}

func (s *Store) SaveSystemSetting(arg0 *model.SystemSetting) error {
	return MapError(s.repo.SaveSystemSetting(arg0))
}

func (s *Store) LatestPaymentProviderConfig(arg0 string) (*model.PaymentProviderConfig, error) {
	value0, err := s.repo.LatestPaymentProviderConfig(arg0)
	return value0, MapError(err)
}

func (s *Store) PaymentOrderCountForProvider(arg0 string) (int64, error) {
	value0, err := s.repo.PaymentOrderCountForProvider(arg0)
	return value0, MapError(err)
}

func (s *Store) CreatePaymentProviderConfig(arg0 *model.PaymentProviderConfig) error {
	return MapError(s.repo.CreatePaymentProviderConfig(arg0))
}

func (s *Store) PaymentOrders(arg0 context.Context, arg1 payment.OrderFilter, arg2 int) ([]model.PaymentOrder, map[string]model.User, error) {
	value0, value1, err := s.repo.WithContext(arg0).ExportPaymentOrders(repository.PaymentOrderFilter{Status: arg1.Status, Keyword: arg1.Keyword, ProviderID: arg1.ProviderID, TimeField: arg1.TimeField, From: arg1.From, Until: arg1.Until}, arg2)
	return value0, value1, MapError(err)
}

func (s *Store) ReconciliationRuns(arg0 context.Context, arg1 payment.ReconciliationFilter, arg2 int) ([]model.PaymentReconciliationRun, error) {
	value0, err := s.repo.WithContext(arg0).ExportPaymentReconciliations(repository.PaymentReconciliationFilter{ProviderID: arg1.ProviderID, Status: arg1.Status, From: arg1.From, To: arg1.To}, arg2)
	return value0, MapError(err)
}

func (s *Store) ReconciliationItems(arg0 context.Context, arg1 string, arg2 string, arg3 int) (model.PaymentReconciliationRun, []model.PaymentReconciliationItem, error) {
	value0, value1, err := s.repo.WithContext(arg0).ExportPaymentReconciliationItems(arg1, arg2, arg3)
	return value0, value1, MapError(err)
}

func (s *Store) TopupProducts(arg0 bool) ([]model.TopupProduct, error) {
	value0, err := s.repo.TopupProducts(arg0)
	return value0, MapError(err)
}

func (s *Store) CreateTopupProduct(arg0 *model.TopupProduct) error {
	return MapError(s.repo.CreateTopupProduct(arg0))
}

func (s *Store) UpdateTopupProduct(arg0 string, arg1 func(*model.TopupProduct) (*model.TopupProduct, error)) error {
	return MapError(s.repo.UpdateTopupProduct(arg0, arg1))
}

func (s *Store) PaymentOrderByIdempotency(arg0 string, arg1 string) (*model.PaymentOrder, error) {
	value0, err := s.repo.PaymentOrderByIdempotency(arg0, arg1)
	return value0, MapError(err)
}

func (s *Store) PaymentOrderForUser(arg0 string, arg1 string) (*model.PaymentOrder, error) {
	value0, err := s.repo.PaymentOrderForUser(arg0, arg1)
	return value0, MapError(err)
}

func (s *Store) CreatePaymentOrderWithProductReservation(arg0 *model.PaymentOrder) (*model.PaymentOrder, bool, error) {
	value0, value1, err := s.repo.CreatePaymentOrderWithProductReservation(arg0)
	return value0, value1, MapError(err)
}

func (s *Store) SetPaymentOrderCheckout(arg0 string, arg1 string, arg2 string, arg3 time.Time) error {
	return MapError(s.repo.SetPaymentOrderCheckout(arg0, arg1, arg2, arg3))
}

func (s *Store) SetPaymentOrderCreateFailure(arg0 string, arg1 string) error {
	return MapError(s.repo.SetPaymentOrderCreateFailure(arg0, arg1))
}

func (s *Store) AdminPaymentOrders(arg0 payment.OrderFilter, arg1 int, arg2 int) ([]model.PaymentOrder, int64, error) {
	value0, value1, err := s.repo.AdminPaymentOrders(repository.PaymentOrderFilter{Status: arg0.Status, Keyword: arg0.Keyword, ProviderID: arg0.ProviderID, TimeField: arg0.TimeField, From: arg0.From, Until: arg0.Until}, arg1, arg2)
	return value0, value1, MapError(err)
}

func (s *Store) UsersByIDs(arg0 []string) (map[string]model.User, error) {
	value0, err := s.repo.UsersByIDs(arg0)
	return value0, MapError(err)
}

func (s *Store) PendingPaymentNotifications(arg0 int) ([]model.PaymentNotification, error) {
	value0, err := s.repo.PendingPaymentNotifications(arg0)
	return value0, MapError(err)
}

func (s *Store) ClaimExpiredPaymentOrders(arg0 int) ([]model.PaymentOrder, error) {
	value0, err := s.repo.ClaimExpiredPaymentOrders(arg0)
	return value0, MapError(err)
}

func (s *Store) RestoreClosingPaymentOrder(arg0 string, arg1 string) error {
	return MapError(s.repo.RestoreClosingPaymentOrder(arg0, arg1))
}

func (s *Store) PaymentOrdersNeedingQuery(arg0 time.Time, arg1 int) ([]model.PaymentOrder, error) {
	value0, err := s.repo.PaymentOrdersNeedingQuery(arg0, arg1)
	return value0, MapError(err)
}

func (s *Store) BeginPaymentReconciliation(arg0 *model.PaymentReconciliationRun) (*model.PaymentReconciliationRun, bool, error) {
	value0, value1, err := s.repo.BeginPaymentReconciliation(arg0)
	return value0, value1, MapError(err)
}

func (s *Store) CompletePaymentReconciliation(arg0 string, arg1 []model.PaymentReconciliationItem, arg2 int, arg3 int, arg4 int) error {
	return MapError(s.repo.CompletePaymentReconciliation(arg0, arg1, arg2, arg3, arg4))
}

func (s *Store) FailPaymentReconciliation(arg0 string, arg1 string) error {
	return MapError(s.repo.FailPaymentReconciliation(arg0, arg1))
}

func (s *Store) PaymentReconciliationRun(arg0 string) (*model.PaymentReconciliationRun, error) {
	value0, err := s.repo.PaymentReconciliationRun(arg0)
	return value0, MapError(err)
}

func (s *Store) PaymentReconciliationRunByDate(arg0 string, arg1 string) (*model.PaymentReconciliationRun, error) {
	value0, err := s.repo.PaymentReconciliationRunByDate(arg0, arg1)
	return value0, MapError(err)
}

func (s *Store) AdminPaymentReconciliationRuns(arg0 payment.ReconciliationFilter, arg1 int, arg2 int) ([]model.PaymentReconciliationRun, int64, error) {
	value0, value1, err := s.repo.AdminPaymentReconciliationRuns(repository.PaymentReconciliationFilter{ProviderID: arg0.ProviderID, Status: arg0.Status, From: arg0.From, To: arg0.To}, arg1, arg2)
	return value0, value1, MapError(err)
}

func (s *Store) PaymentReconciliationItems(arg0 string, arg1 string, arg2 int, arg3 int) ([]model.PaymentReconciliationItem, int64, error) {
	value0, value1, err := s.repo.PaymentReconciliationItems(arg0, arg1, arg2, arg3)
	return value0, value1, MapError(err)
}

func (s *Store) CreditedPaymentOrdersBetween(arg0 string, arg1 time.Time, arg2 time.Time) ([]model.PaymentOrder, error) {
	value0, err := s.repo.CreditedPaymentOrdersBetween(arg0, arg1, arg2)
	return value0, MapError(err)
}

func (s *Store) UnresolvedPaymentOrderCandidateCountOverlapping(arg0 string, arg1 time.Time, arg2 time.Time) (int64, error) {
	value0, err := s.repo.UnresolvedPaymentOrderCandidateCountOverlapping(arg0, arg1, arg2)
	return value0, MapError(err)
}
