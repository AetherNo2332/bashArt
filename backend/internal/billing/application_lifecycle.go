package billing

import (
	"context"
	"log/slog"
)

func (s *Application) StartWorkers() {
	if err := s.ready(); err != nil {
		slog.Error("billing workers unavailable", "error", err)
		return
	}
	s.StartBillingReviewAudit()
	s.StartBillingAutoRefundWorker()
	s.StartConsumptionReportWorker()
}

func (s *Application) MarkBillingRunning(orderID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return NewLifecycle(s.deps.Store).MarkRunning(orderID)
}

func (s *Application) SettleBilling(orderID, providerRequestID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return NewLifecycle(s.deps.Store).Settle(orderID, providerRequestID)
}

func (s *Application) RefundBilling(orderID, reason string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return NewLifecycle(s.deps.Store).Refund(orderID, reason)
}

func (s *Application) MarkBillingUncertain(orderID, reason string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return NewLifecycle(s.deps.Store).MarkUncertain(orderID, reason)
}

// Settings queries retain their context-bound store and do not start workers.
func (s *Application) AutoRefundSetting(ctx context.Context) (BillingAutoRefundSetting, error) {
	if err := s.ready(); err != nil {
		return BillingAutoRefundSetting{}, err
	}
	store := s.deps.AutoRefundStore(ctx)
	if nilFinancePort(store) {
		return BillingAutoRefundSetting{}, ErrUnavailable
	}
	return LoadBillingAutoRefundSetting(store)
}
