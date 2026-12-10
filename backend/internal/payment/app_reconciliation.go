package payment

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var paymentBillLocation = BillLocation()

type RunPaymentReconciliationRequest struct {
	ProviderID string `json:"providerId"`
	BillDate   string `json:"billDate"`
}

type AdminPaymentReconciliationPage struct {
	Runs  []model.PaymentReconciliationRun `json:"runs"`
	Total int64                            `json:"total"`
	Page  int                              `json:"page"`
	Limit int                              `json:"pageSize"`
}

type AdminPaymentReconciliationItemPage struct {
	Run   model.PaymentReconciliationRun    `json:"run"`
	Items []model.PaymentReconciliationItem `json:"items"`
	Total int64                             `json:"total"`
	Page  int                               `json:"page"`
	Limit int                               `json:"pageSize"`
}

func (s *AppService) RunPaymentReconciliation(ctx context.Context, actor *model.User, request RunPaymentReconciliationRequest) (*model.PaymentReconciliationRun, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.runPaymentReconciliation(ctx, actor, strings.TrimSpace(request.ProviderID), strings.TrimSpace(request.BillDate))
}

func (s *AppService) runPaymentReconciliation(ctx context.Context, actor *model.User, providerID, billDateValue string) (*model.PaymentReconciliationRun, error) {
	provider, ok := s.RegistrySnapshot().Get(providerID)
	if !ok {
		return nil, kernel.BadAuthRequest("未知支付渠道")
	}
	billDate, err := ParseBillDate(billDateValue, time.Now())
	if err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	config, err := s.store.LatestPaymentProviderConfig(providerID)
	if errors.Is(err, ErrNotFound) {
		return nil, kernel.BadAuthRequest("支付渠道尚未配置")
	}
	if err != nil {
		return nil, err
	}
	values, err := s.decryptPaymentConfig(config)
	if err != nil {
		return nil, err
	}
	if err := provider.ValidateConfig(values); err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	startedBy := "system"
	if actor != nil {
		startedBy = actor.ID
	}
	run, started, err := s.store.BeginPaymentReconciliation(&model.PaymentReconciliationRun{
		ID: kernel.NewID(), ProviderID: providerID, ConfigID: config.ID, BillDate: billDateValue,
		Status: model.PaymentReconciliationRunning, StartedBy: startedBy, StartedAt: time.Now(),
	})
	if err != nil || !started {
		return run, err
	}
	if actor != nil {
		if err := s.appendAdminAudit(actor, "payment_reconciliation.run", "payment_provider", providerID, "执行支付渠道对账", map[string]any{"billDate": billDateValue, "runId": run.ID}); err != nil {
			_ = s.store.FailPaymentReconciliation(run.ID, safePaymentError(err))
			return nil, err
		}
	}

	start := billDate.In(paymentBillLocation)
	end := start.AddDate(0, 0, 1)
	localCredited, err := s.store.CreditedPaymentOrdersBetween(providerID, start, end)
	if err != nil {
		return s.failPaymentReconciliation(run, err)
	}
	records, err := provider.DownloadTradeBill(ctx, values, billDate)
	if errors.Is(err, ErrTradeBillNotFound) && len(localCredited) == 0 {
		candidateCount, countErr := s.store.UnresolvedPaymentOrderCandidateCountOverlapping(providerID, start, end)
		if countErr != nil {
			return s.failPaymentReconciliation(run, countErr)
		}
		if candidateCount == 0 {
			records = []BillRecord{}
			err = nil
		}
	}
	if err != nil {
		return s.failPaymentReconciliation(run, err)
	}

	comparison, err := CompareReconciliation(ctx, ReconcileDeps{
		Store: s.store,
		Confirm: func(ctx context.Context, merchantOrderNo string) (Result, error) {
			return provider.QueryOrder(ctx, values, QueryRequest{MerchantOrderNo: merchantOrderNo})
		},
		Hooks: s.paymentCreditHooks(),
		NewID: kernel.NewID,
		Now:   time.Now,
	}, run.ID, run.ProviderID, billDate, records, localCredited)
	if err != nil {
		return s.failPaymentReconciliation(run, err)
	}
	if err := s.store.CompletePaymentReconciliation(run.ID, comparison.Items, comparison.Matched, comparison.Recovered, comparison.Failed); err != nil {
		return s.failPaymentReconciliation(run, err)
	}
	return s.store.PaymentReconciliationRun(run.ID)
}

func (s *AppService) failPaymentReconciliation(run *model.PaymentReconciliationRun, cause error) (*model.PaymentReconciliationRun, error) {
	if run != nil {
		_ = s.store.FailPaymentReconciliation(run.ID, SafeReconciliationError(cause))
		if latest, err := s.store.PaymentReconciliationRun(run.ID); err == nil {
			run = latest
		}
	}
	return run, kernel.WrapAppError(http.StatusBadGateway, "支付渠道对账失败，请稍后重试", cause)
}

func (s *AppService) AdminPaymentReconciliationPage(actor *model.User, query PaymentReconciliationQuery, page, limit int) (*AdminPaymentReconciliationPage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	filter, err := query.filter()
	if err != nil {
		return nil, err
	}
	runs, total, err := s.store.AdminPaymentReconciliationRuns(filter, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	return &AdminPaymentReconciliationPage{Runs: runs, Total: total, Page: page, Limit: limit}, nil
}

func (s *AppService) AdminPaymentReconciliationItems(actor *model.User, runID, result string, page, limit int) (*AdminPaymentReconciliationItemPage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	if err := ValidateResult(result); err != nil {
		return nil, err
	}
	run, err := s.store.PaymentReconciliationRun(runID)
	if err != nil {
		return nil, err
	}
	items, total, err := s.store.PaymentReconciliationItems(run.ID, result, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	return &AdminPaymentReconciliationItemPage{Run: *run, Items: items, Total: total, Page: page, Limit: limit}, nil
}

func (s *AppService) maybeRunDailyPaymentReconciliation(ctx context.Context) {
	now := time.Now().In(paymentBillLocation)
	if now.Hour() < 10 || (now.Hour() == 10 && now.Minute() < 15) {
		return
	}
	billDate := now.AddDate(0, 0, -1).Format("2006-01-02")
	registry := s.RegistrySnapshot()
	for _, descriptor := range registry.Descriptors() {
		config, err := s.store.LatestPaymentProviderConfig(descriptor.ID)
		if err != nil {
			continue
		}
		// Disabling a channel stops new orders, but must not stop T+1
		// reconciliation for payments created before it was disabled.
		provider, ok := registry.Get(descriptor.ID)
		if !ok {
			continue
		}
		values, err := s.decryptPaymentConfig(config)
		if err != nil || provider.ValidateConfig(values) != nil {
			continue
		}
		existing, err := s.store.PaymentReconciliationRunByDate(descriptor.ID, billDate)
		if err == nil {
			if existing.Status == model.PaymentReconciliationCompleted || (existing.Status == model.PaymentReconciliationRunning && existing.UpdatedAt.After(time.Now().Add(-30*time.Minute))) || (existing.Status == model.PaymentReconciliationFailed && existing.UpdatedAt.After(time.Now().Add(-30*time.Minute))) {
				continue
			}
		} else if !errors.Is(err, ErrNotFound) {
			continue
		}
		providerContext, cancel := context.WithTimeout(ctx, 2*time.Minute)
		if _, err := s.runPaymentReconciliation(providerContext, nil, descriptor.ID, billDate); err != nil {
			// The persisted run contains a safe error code. The worker retries
			// failed T+1 runs after the cooldown above.
		}
		cancel()
	}
}
