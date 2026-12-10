package payment

import (
	"context"
	"errors"
	"net/http"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const paymentExportLimit = ExportLimit

type PaymentOrderQuery struct {
	Status, Keyword, ProviderID, TimeField, From, To string
}

type PaymentReconciliationQuery struct {
	ProviderID, Status, From, To string
}

func (q PaymentOrderQuery) filter() (OrderFilter, error) {
	return BuildOrderFilter(q.Status, q.Keyword, q.ProviderID, q.TimeField, q.From, q.To)
}

func (q PaymentReconciliationQuery) filter() (ReconciliationFilter, error) {
	return BuildReconciliationFilter(q.ProviderID, q.Status, q.From, q.To)
}

func (s *AppService) AdminPaymentOrdersCSV(ctx context.Context, actor *model.User, query PaymentOrderQuery) ([]byte, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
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
	if err := CheckExportSize(len(orders)); err != nil {
		return nil, err
	}
	return EncodeCSV(OrderCSVRows(orders, users, s.paymentExportProviderName))
}

func (s *AppService) AdminPaymentReconciliationsCSV(ctx context.Context, actor *model.User, query PaymentReconciliationQuery) ([]byte, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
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
	if err := CheckExportSize(len(runs)); err != nil {
		return nil, err
	}
	return EncodeCSV(ReconciliationCSVRows(runs, s.paymentExportProviderName))
}

func (s *AppService) AdminPaymentReconciliationItemsCSV(ctx context.Context, actor *model.User, runID, result string) ([]byte, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if err := ValidateResult(result); err != nil {
		return nil, err
	}
	run, items, err := s.paymentExportStore().ReconciliationItems(ctx, runID, result, paymentExportLimit+1)
	if errors.Is(err, ErrReconciliationRunning) {
		return nil, kernel.NewAppError(http.StatusConflict, "对账正在执行，请完成后再导出")
	}
	if err != nil {
		return nil, err
	}
	if run.Status != model.PaymentReconciliationCompleted {
		return nil, kernel.NewAppError(http.StatusConflict, "本次对账未完成，请导出汇总查看失败原因")
	}
	if err := CheckExportSize(len(items)); err != nil {
		return nil, err
	}
	return EncodeCSV(ReconciliationItemCSVRows(run, items, s.paymentExportProviderName))
}

func (s *AppService) paymentExportProviderName(id string) string {
	return ProviderName(s.RegistrySnapshot(), id)
}

func (s *AppService) paymentExportStore() ExportStore { return s.store }
