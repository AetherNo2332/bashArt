package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

var paymentBillLocation = payment.BillLocation()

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

func (s *Service) RunPaymentReconciliation(ctx context.Context, actor *model.User, request RunPaymentReconciliationRequest) (*model.PaymentReconciliationRun, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.runPaymentReconciliation(ctx, actor, strings.TrimSpace(request.ProviderID), strings.TrimSpace(request.BillDate))
}

func (s *Service) runPaymentReconciliation(ctx context.Context, actor *model.User, providerID, billDateValue string) (*model.PaymentReconciliationRun, error) {
	provider, ok := s.paymentRegistry.Get(providerID)
	if !ok {
		return nil, BadAuthRequest("未知支付渠道")
	}
	billDate, err := payment.ParseBillDate(billDateValue, time.Now())
	if err != nil {
		return nil, BadAuthRequest(err.Error())
	}
	config, err := s.repo.LatestPaymentProviderConfig(providerID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, BadAuthRequest("支付渠道尚未配置")
	}
	if err != nil {
		return nil, err
	}
	values, err := s.decryptPaymentConfig(config)
	if err != nil {
		return nil, err
	}
	if err := provider.ValidateConfig(values); err != nil {
		return nil, BadAuthRequest(err.Error())
	}
	startedBy := "system"
	if actor != nil {
		startedBy = actor.ID
	}
	run, started, err := s.repo.BeginPaymentReconciliation(&model.PaymentReconciliationRun{
		ID: newID(), ProviderID: providerID, ConfigID: config.ID, BillDate: billDateValue,
		Status: model.PaymentReconciliationRunning, StartedBy: startedBy, StartedAt: time.Now(),
	})
	if err != nil || !started {
		return run, err
	}
	if actor != nil {
		if err := s.appendAdminAudit(actor, "payment_reconciliation.run", "payment_provider", providerID, "执行支付渠道对账", map[string]any{"billDate": billDateValue, "runId": run.ID}); err != nil {
			_ = s.repo.FailPaymentReconciliation(run.ID, safePaymentError(err))
			return nil, err
		}
	}

	start := billDate.In(paymentBillLocation)
	end := start.AddDate(0, 0, 1)
	localCredited, err := s.repo.CreditedPaymentOrdersBetween(providerID, start, end)
	if err != nil {
		return s.failPaymentReconciliation(run, err)
	}
	records, err := provider.DownloadTradeBill(ctx, values, billDate)
	if errors.Is(err, payment.ErrTradeBillNotFound) && len(localCredited) == 0 {
		candidateCount, countErr := s.repo.UnresolvedPaymentOrderCandidateCountOverlapping(providerID, start, end)
		if countErr != nil {
			return s.failPaymentReconciliation(run, countErr)
		}
		if candidateCount == 0 {
			records = []payment.BillRecord{}
			err = nil
		}
	}
	if err != nil {
		return s.failPaymentReconciliation(run, err)
	}

	comparison, err := payment.CompareReconciliation(ctx, payment.ReconcileDeps{
		Store: paymentRepository{Repository: s.repo},
		Confirm: func(ctx context.Context, merchantOrderNo string) (payment.Result, error) {
			return provider.QueryOrder(ctx, values, payment.QueryRequest{MerchantOrderNo: merchantOrderNo})
		},
		Hooks: s.paymentCreditHooks(),
		NewID: newID,
		Now:   time.Now,
	}, run.ID, run.ProviderID, billDate, records, localCredited)
	if err != nil {
		return s.failPaymentReconciliation(run, err)
	}
	if err := s.repo.CompletePaymentReconciliation(run.ID, comparison.Items, comparison.Matched, comparison.Recovered, comparison.Failed); err != nil {
		return s.failPaymentReconciliation(run, err)
	}
	return s.repo.PaymentReconciliationRun(run.ID)
}

func (s *Service) failPaymentReconciliation(run *model.PaymentReconciliationRun, cause error) (*model.PaymentReconciliationRun, error) {
	if run != nil {
		_ = s.repo.FailPaymentReconciliation(run.ID, payment.SafeReconciliationError(cause))
		if latest, err := s.repo.PaymentReconciliationRun(run.ID); err == nil {
			run = latest
		}
	}
	return run, WrapAppError(http.StatusBadGateway, "支付渠道对账失败，请稍后重试", cause)
}

func (s *Service) AdminPaymentReconciliationPage(actor *model.User, query PaymentReconciliationQuery, page, limit int) (*AdminPaymentReconciliationPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	filter, err := query.filter()
	if err != nil {
		return nil, err
	}
	runs, total, err := s.repo.AdminPaymentReconciliationRuns(repositoryReconciliationFilter(filter), limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	return &AdminPaymentReconciliationPage{Runs: runs, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) AdminPaymentReconciliationItems(actor *model.User, runID, result string, page, limit int) (*AdminPaymentReconciliationItemPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	if err := payment.ValidateResult(result); err != nil {
		return nil, err
	}
	run, err := s.repo.PaymentReconciliationRun(runID)
	if err != nil {
		return nil, err
	}
	items, total, err := s.repo.PaymentReconciliationItems(run.ID, result, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	return &AdminPaymentReconciliationItemPage{Run: *run, Items: items, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) maybeRunDailyPaymentReconciliation(ctx context.Context) {
	now := time.Now().In(paymentBillLocation)
	if now.Hour() < 10 || (now.Hour() == 10 && now.Minute() < 15) {
		return
	}
	billDate := now.AddDate(0, 0, -1).Format("2006-01-02")
	for _, descriptor := range s.paymentRegistry.Descriptors() {
		config, err := s.repo.LatestPaymentProviderConfig(descriptor.ID)
		if err != nil {
			continue
		}
		// Disabling a channel stops new orders, but must not stop T+1
		// reconciliation for payments created before it was disabled.
		provider, ok := s.paymentRegistry.Get(descriptor.ID)
		if !ok {
			continue
		}
		values, err := s.decryptPaymentConfig(config)
		if err != nil || provider.ValidateConfig(values) != nil {
			continue
		}
		existing, err := s.repo.PaymentReconciliationRunByDate(descriptor.ID, billDate)
		if err == nil {
			if existing.Status == model.PaymentReconciliationCompleted || (existing.Status == model.PaymentReconciliationRunning && existing.UpdatedAt.After(time.Now().Add(-30*time.Minute))) || (existing.Status == model.PaymentReconciliationFailed && existing.UpdatedAt.After(time.Now().Add(-30*time.Minute))) {
				continue
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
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

// repositoryReconciliationFilter converts the domain filter back into the
// repository query type at the persistence boundary.
func repositoryReconciliationFilter(filter payment.ReconciliationFilter) repository.PaymentReconciliationFilter {
	return repository.PaymentReconciliationFilter{ProviderID: filter.ProviderID, Status: filter.Status, From: filter.From, To: filter.To}
}
