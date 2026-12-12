package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
)

const paymentExportLimit = payment.ExportLimit

type PaymentOrderQuery struct {
	Status, Keyword, ProviderID, TimeField, From, To string
}

type PaymentReconciliationQuery struct {
	ProviderID, Status, From, To string
}

func (q PaymentOrderQuery) filter() (payment.OrderFilter, error) {
	return payment.BuildOrderFilter(q.Status, q.Keyword, q.ProviderID, q.TimeField, q.From, q.To)
}

func (q PaymentReconciliationQuery) filter() (payment.ReconciliationFilter, error) {
	return payment.BuildReconciliationFilter(q.ProviderID, q.Status, q.From, q.To)
}

func validatePaymentResult(result string) error {
	return payment.ValidateResult(result)
}

func checkPaymentExportSize(size int) error {
	return payment.CheckExportSize(size)
}

func (s *Service) AdminPaymentOrdersCSV(ctx context.Context, actor *model.User, query PaymentOrderQuery) ([]byte, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	filter, err := query.filter()
	if err != nil {
		return nil, err
	}
	orders, users, err := s.paymentExportStore().PaymentOrders(ctx, filter, paymentExportLimit+1)
	if err != nil {
		return nil, err
	}
	if err := checkPaymentExportSize(len(orders)); err != nil {
		return nil, err
	}
	return paymentCSV(payment.OrderCSVRows(orders, users, s.paymentExportProviderName))
}

func (s *Service) AdminPaymentReconciliationsCSV(ctx context.Context, actor *model.User, query PaymentReconciliationQuery) ([]byte, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	filter, err := query.filter()
	if err != nil {
		return nil, err
	}
	runs, err := s.paymentExportStore().ReconciliationRuns(ctx, filter, paymentExportLimit+1)
	if err != nil {
		return nil, err
	}
	if err := checkPaymentExportSize(len(runs)); err != nil {
		return nil, err
	}
	return paymentCSV(payment.ReconciliationCSVRows(runs, s.paymentExportProviderName))
}

func (s *Service) AdminPaymentReconciliationItemsCSV(ctx context.Context, actor *model.User, runID, result string) ([]byte, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if err := validatePaymentResult(result); err != nil {
		return nil, err
	}
	run, items, err := s.paymentExportStore().ReconciliationItems(ctx, runID, result, paymentExportLimit+1)
	if errors.Is(err, payment.ErrReconciliationRunning) {
		return nil, NewAppError(http.StatusConflict, "对账正在执行，请完成后再导出")
	}
	if err != nil {
		return nil, err
	}
	if run.Status != model.PaymentReconciliationCompleted {
		return nil, NewAppError(http.StatusConflict, "本次对账未完成，请导出汇总查看失败原因")
	}
	if err := checkPaymentExportSize(len(items)); err != nil {
		return nil, err
	}
	return paymentCSV(payment.ReconciliationItemCSVRows(run, items, s.paymentExportProviderName))
}

func paymentCSV(rows [][]string) ([]byte, error) {
	return payment.EncodeCSV(rows)
}

func paymentCSVText(value string) string {
	return payment.CSVText(value)
}

func paymentCSVIdentifier(value string) string {
	return payment.CSVIdentifier(value)
}

func paymentDecimal(value int64, places int, trim bool) string {
	return payment.Decimal(value, places, trim)
}

func paymentCSVTime(value *time.Time) string {
	return payment.CSVTime(value)
}

func (s *Service) paymentExportProviderName(id string) string {
	return payment.ProviderName(s.paymentRegistry, id)
}

// paymentExportStore adapts the GORM export queries to the payment port. The
// running-run sentinel is translated so the HTTP layer keeps its 409 mapping.
type paymentExportStore struct {
	*repository.Repository
}

func (s *Service) paymentExportStore() payment.ExportStore {
	return paymentExportStore{Repository: s.repo}
}

func (e paymentExportStore) PaymentOrders(ctx context.Context, filter payment.OrderFilter, limit int) ([]model.PaymentOrder, map[string]model.User, error) {
	return e.Repository.WithContext(ctx).ExportPaymentOrders(repositoryOrderFilter(filter), limit)
}

func (e paymentExportStore) ReconciliationRuns(ctx context.Context, filter payment.ReconciliationFilter, limit int) ([]model.PaymentReconciliationRun, error) {
	return e.Repository.WithContext(ctx).ExportPaymentReconciliations(repositoryReconciliationFilter(filter), limit)
}

func (e paymentExportStore) ReconciliationItems(ctx context.Context, runID, result string, limit int) (model.PaymentReconciliationRun, []model.PaymentReconciliationItem, error) {
	run, items, err := e.Repository.WithContext(ctx).ExportPaymentReconciliationItems(runID, result, limit)
	if errors.Is(err, repository.ErrPaymentReconciliationRunning) {
		err = payment.ErrReconciliationRunning
	}
	return run, items, err
}

// repositoryOrderFilter converts the domain filter back into the repository
// query type at the persistence boundary.
func repositoryOrderFilter(filter payment.OrderFilter) repository.PaymentOrderFilter {
	return repository.PaymentOrderFilter{
		Status: filter.Status, Keyword: filter.Keyword, ProviderID: filter.ProviderID,
		TimeField: filter.TimeField, From: filter.From, Until: filter.Until,
	}
}
