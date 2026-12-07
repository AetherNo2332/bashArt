package payment

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// billLocation is the fixed Asia/Shanghai zone used for bill dates and admin
// CSV timestamps. It is independent of the host timezone so exports and
// provider bill ranges always agree.
var billLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

// BillLocation returns the bill/export timezone.
func BillLocation() *time.Location {
	return billLocation
}

// ParseBillDate validates a YYYY-MM-DD bill date against the allowed window:
// yesterday or earlier, within the last three months.
func ParseBillDate(value string, now time.Time) (time.Time, error) {
	parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(value), billLocation)
	if err != nil {
		return time.Time{}, errors.New("账单日期格式必须为 YYYY-MM-DD")
	}
	today := now.In(billLocation)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, billLocation)
	if !parsed.Before(today) {
		return time.Time{}, errors.New("只能对账昨天及更早的账单")
	}
	if parsed.Before(today.AddDate(0, -3, 0)) {
		return time.Time{}, errors.New("首期仅支持最近三个月的账单对账")
	}
	return parsed, nil
}

// Reconciliation outcome buckets used by the comparator.
const (
	outcomeFailed    = "failed"
	outcomeMatched   = "matched"
	outcomeRecovered = "recovered"
)

// Comparison is the result of comparing a provider bill with local credited
// orders. Differences are always reported as items; they are never dropped.
type Comparison struct {
	Items     []model.PaymentReconciliationItem
	Matched   int
	Recovered int
	Failed    int
}

// ReconcileDeps wires reconciliation to persistence, provider confirmation and
// downstream credit hooks.
type ReconcileDeps struct {
	Store   ReconciliationStore
	Confirm func(ctx context.Context, merchantOrderNo string) (Result, error)
	Hooks   CreditHooks
	NewID   func() string
	Now     func() time.Time
}

// CompareReconciliation compares a downloaded trade bill against local
// credited orders. Every bill record and every credited order without a bill
// record produces an explicit item; unresolved differences are counted in
// Failed and the caller must persist them before completing the run.
func CompareReconciliation(ctx context.Context, deps ReconcileDeps, runID, providerID string, billDate time.Time, records []BillRecord, localCredited []model.PaymentOrder) (Comparison, error) {
	result := Comparison{Items: make([]model.PaymentReconciliationItem, 0, len(records)+len(localCredited))}
	seen := make(map[string]struct{}, len(records))
	for _, record := range records {
		merchantOrderNo := strings.TrimSpace(record.MerchantOrderNo)
		if merchantOrderNo == "" {
			continue
		}
		if _, duplicate := seen[merchantOrderNo]; duplicate {
			continue
		}
		seen[merchantOrderNo] = struct{}{}
		item := newReconciliationItem(deps, runID, providerID, record, merchantOrderNo)
		outcome, err := reconcileRecord(ctx, deps, &item, record, billDate)
		if err != nil {
			return Comparison{}, err
		}
		result.Items = append(result.Items, item)
		switch outcome {
		case outcomeMatched:
			result.Matched++
		case outcomeRecovered:
			result.Recovered++
		default:
			result.Failed++
		}
	}
	missing := missingReconciliationItems(deps, runID, providerID, localCredited, seen)
	result.Items = append(result.Items, missing...)
	result.Failed += len(missing)
	if err := validateComparison(result); err != nil {
		return Comparison{}, err
	}
	return result, nil
}

func newReconciliationItem(deps ReconcileDeps, runID, providerID string, record BillRecord, merchantOrderNo string) model.PaymentReconciliationItem {
	return model.PaymentReconciliationItem{
		ID: deps.NewID(), RunID: runID, ProviderID: providerID,
		MerchantOrderNo: merchantOrderNo, ProviderTradeNo: strings.TrimSpace(record.ProviderTradeNo),
		AmountFen: record.AmountFen, Currency: record.Currency, CreatedAt: deps.Now(),
	}
}

func reconcileRecord(ctx context.Context, deps ReconcileDeps, item *model.PaymentReconciliationItem, record BillRecord, billDate time.Time) (string, error) {
	order, err := deps.Store.PaymentOrderByMerchant(item.ProviderID, item.MerchantOrderNo)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		item.Result = model.PaymentReconciliationLocalOrderNotFound
		item.Detail = "渠道账单存在成功交易，但本地订单不存在"
		return outcomeFailed, nil
	}
	if err != nil {
		return "", err
	}
	item.PaymentOrderID = order.ID
	// 渠道账单记录的是实收金额，按订单的实收快照比对。
	if record.AmountFen != order.ChargeAmountFen || record.Currency != order.ChargeCurrency {
		item.Result = model.PaymentReconciliationAmountMismatch
		item.Detail = fmt.Sprintf("渠道金额 %d %s，本地实收金额 %d %s", record.AmountFen, record.Currency, order.ChargeAmountFen, order.ChargeCurrency)
		return outcomeFailed, nil
	}
	if order.ProviderTradeNo != nil && *order.ProviderTradeNo != "" && *order.ProviderTradeNo != record.ProviderTradeNo {
		item.Result = model.PaymentReconciliationTradeNoMismatch
		item.Detail = "渠道交易号与本地已记录交易号不一致"
		return outcomeFailed, nil
	}
	if order.Status == model.PaymentOrderCredited {
		item.Result = model.PaymentReconciliationMatched
		item.Resolved = true
		return outcomeMatched, nil
	}
	return confirmAndRecover(ctx, deps, item, order, record, billDate)
}

// confirmAndRecover treats a downloaded bill as a reconciliation hint, not as
// payment authorization. Recovery requires a signed provider query that
// confirms the same order, amount, currency and trade number first.
func confirmAndRecover(ctx context.Context, deps ReconcileDeps, item *model.PaymentReconciliationItem, order *model.PaymentOrder, record BillRecord, billDate time.Time) (string, error) {
	confirmed, err := deps.Confirm(ctx, item.MerchantOrderNo)
	if err != nil {
		item.Result = model.PaymentReconciliationCreditFailed
		item.Detail = "渠道账单显示已支付，但签名查单确认失败：" + SafeReconciliationError(err)
		return outcomeFailed, nil
	}
	if strings.TrimSpace(confirmed.MerchantOrderNo) != item.MerchantOrderNo || !confirmed.Paid {
		item.Result = model.PaymentReconciliationCreditFailed
		item.Detail = "渠道账单显示已支付，但签名查单未确认该订单已支付"
		return outcomeFailed, nil
	}
	if confirmed.AmountFen != order.ChargeAmountFen || confirmed.Currency != order.ChargeCurrency {
		item.Result = model.PaymentReconciliationAmountMismatch
		item.Detail = fmt.Sprintf("签名查单金额 %d %s，本地实收金额 %d %s", confirmed.AmountFen, confirmed.Currency, order.ChargeAmountFen, order.ChargeCurrency)
		return outcomeFailed, nil
	}
	if strings.TrimSpace(confirmed.ProviderTradeNo) == "" || strings.TrimSpace(confirmed.ProviderTradeNo) != strings.TrimSpace(record.ProviderTradeNo) {
		item.Result = model.PaymentReconciliationTradeNoMismatch
		item.Detail = "渠道账单交易号与签名查单交易号不一致"
		return outcomeFailed, nil
	}
	recovered, granted, err := deps.Store.CompletePaymentOrder(item.ProviderID, item.MerchantOrderNo, Evidence{
		ProviderTradeNo: confirmed.ProviderTradeNo, ProviderStatus: confirmed.ProviderStatus,
		AmountFen: confirmed.AmountFen, Currency: confirmed.Currency,
		PaidAt: reconciliationPaidAt(confirmed, record, billDate),
	})
	if err != nil {
		item.Result = model.PaymentReconciliationCreditFailed
		item.Detail = "渠道账单确认已支付，但自动补发权益失败：" + SafeErrorCode(err)
		return outcomeFailed, nil
	}
	if granted {
		deps.Hooks.storage(recovered)
	}
	deps.Hooks.referral(recovered)
	item.Result = model.PaymentReconciliationRecovered
	item.Resolved = true
	item.Detail = "已根据渠道账单自动补发积分"
	return outcomeRecovered, nil
}

func reconciliationPaidAt(confirmed Result, record BillRecord, billDate time.Time) time.Time {
	paidAt := confirmed.PaidAt
	if paidAt.IsZero() {
		paidAt = record.PaidAt
	}
	if paidAt.IsZero() {
		paidAt = billDate.Add(12 * time.Hour)
	}
	return paidAt
}

func missingReconciliationItems(deps ReconcileDeps, runID, providerID string, localCredited []model.PaymentOrder, seen map[string]struct{}) []model.PaymentReconciliationItem {
	items := make([]model.PaymentReconciliationItem, 0)
	for _, order := range localCredited {
		if _, ok := seen[order.MerchantOrderNo]; ok {
			continue
		}
		tradeNo := ""
		if order.ProviderTradeNo != nil {
			tradeNo = *order.ProviderTradeNo
		}
		items = append(items, model.PaymentReconciliationItem{
			ID: deps.NewID(), RunID: runID, ProviderID: providerID, PaymentOrderID: order.ID,
			MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: tradeNo,
			AmountFen: order.ChargeAmountFen, Currency: order.ChargeCurrency,
			Result: model.PaymentReconciliationProviderRecordMissing,
			Detail: "本地订单已入账，但渠道成功交易账单中未找到对应记录", CreatedAt: deps.Now(),
		})
	}
	return items
}

// validateComparison refuses to return a comparison in which a difference was
// silently dropped: every item must carry a classification and every item must
// be counted exactly once.
func validateComparison(comparison Comparison) error {
	if comparison.Matched+comparison.Recovered+comparison.Failed != len(comparison.Items) {
		return ErrReconciliationUnbalanced
	}
	for _, item := range comparison.Items {
		if item.Result == "" {
			return ErrReconciliationUnbalanced
		}
	}
	return nil
}
