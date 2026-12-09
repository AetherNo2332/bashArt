package billing

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"testing"
	"time"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

// financeScanTestStore preserves the repository's atomic operations and state fences.
type financeScanTestStore struct{ *repository.Repository }

var _ FinanceStore = (*financeScanTestStore)(nil)
var _ AutoRefundStore = (*financeScanTestStore)(nil)
var _ ConsumptionStore = (*financeScanTestStore)(nil)

type financeScanTestMappedError struct {
	cause  error
	target error
}

func (e *financeScanTestMappedError) Error() string        { return e.cause.Error() }
func (e *financeScanTestMappedError) Unwrap() error        { return e.cause }
func (e *financeScanTestMappedError) Is(target error) bool { return target == e.target }

func mapFinanceScanTestError(err error) error {
	switch {
	case errors.Is(err, repository.ErrInsufficientCredits):
		return &financeScanTestMappedError{cause: err, target: ErrInsufficientCredits}
	case errors.Is(err, repository.ErrRedeemCodeInvalid):
		return &financeScanTestMappedError{cause: err, target: ErrRedeemCodeInvalid}
	default:
		return err
	}
}

func (s *financeScanTestStore) RedeemCode(userID, hash, ip string) (*model.CreditAccount, error) {
	account, err := s.Repository.RedeemCode(userID, hash, ip)
	return account, mapFinanceScanTestError(err)
}

func (s *financeScanTestStore) AdjustCredits(userID, actorID string, amount int64, note string) (*model.CreditAccount, error) {
	account, err := s.Repository.AdjustCredits(userID, actorID, amount, note)
	return account, mapFinanceScanTestError(err)
}

func (s *financeScanTestStore) ReserveBillingOrder(order *model.BillingOrder) error {
	return mapFinanceScanTestError(s.Repository.ReserveBillingOrder(order))
}

func (s *financeScanTestStore) AdminRedeemCodes(batchID, status string, limit, offset int) ([]RedeemCodeRow, int64, error) {
	rows, total, err := s.Repository.AdminRedeemCodes(batchID, status, limit, offset)
	if err != nil {
		return nil, total, err
	}
	items := make([]RedeemCodeRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, RedeemCodeRow{
			ID: row.ID, CodeHash: row.CodeHash, CodeSuffix: row.CodeSuffix, Status: row.Status,
			RedeemedBy: row.RedeemedBy, RedeemedUsername: row.RedeemedUsername, RedeemedDisplayName: row.RedeemedDisplayName,
			RedeemedAt: row.RedeemedAt, RedeemedIP: row.RedeemedIP, ExpiresAt: row.ExpiresAt, AmountMicrocredits: row.AmountMicrocredits,
		})
	}
	return items, total, nil
}

func (s *financeScanTestStore) AutoRefundableBillingOrders(limit int, before *AutoRefundCursor) ([]AutoRefundCursor, error) {
	var cursor *repository.BillingAutoRefundCursor
	if before != nil {
		cursor = &repository.BillingAutoRefundCursor{CreatedAt: before.CreatedAt, ID: before.ID}
	}
	rows, err := s.Repository.AutoRefundableBillingOrders(limit, cursor)
	if err != nil {
		return nil, err
	}
	items := make([]AutoRefundCursor, 0, len(rows))
	for _, row := range rows {
		items = append(items, AutoRefundCursor{CreatedAt: row.CreatedAt, ID: row.ID})
	}
	return items, nil
}

func (s *financeScanTestStore) ConsumptionLedger(userID string, from, to time.Time) ([]ConsumptionLedgerRow, error) {
	rows, err := s.Repository.ConsumptionLedger(userID, from, to)
	if err != nil {
		return nil, err
	}
	items := make([]ConsumptionLedgerRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, ConsumptionLedgerRow(row))
	}
	return items, nil
}

func newFinanceScanTestRuntime(t *testing.T, db *gorm.DB) *Application {
	t.Helper()
	repo := repository.New(db)
	store := &financeScanTestStore{Repository: repo}
	domain, err := NewApplication(ApplicationDeps{
		Store: store, Consumption: store,
		AutoRefundStore: func(ctx context.Context) AutoRefundStore {
			return &financeScanTestStore{Repository: repo.WithContext(ctx)}
		},
		StaleReview: func(now time.Time, age time.Duration) (StaleReviewSummary, error) {
			stats, err := repo.StaleBillingReviewStats(now, age)
			return StaleReviewSummary{StaleOrders: stats.Total(), Reserved: stats.Reserved, Running: stats.Running, Uncertain: stats.Uncertain, Oldest: stats.Oldest}, err
		},
		Feature: platform.New(repo, nil, nil), RequireAdmin: channeladmin.RequireAdmin,
		Audit: func(record AuditRecord) error {
			event, err := channeladmin.NewAdminAuditEvent(record.Actor, record.Action, record.TargetType, record.TargetID, record.Summary, record.Metadata)
			if err != nil {
				return err
			}
			return repo.AppendAdminAudit(event)
		},
		EncryptSecret: func(value string) (string, error) { return value, nil }, DecryptSecret: func(value string) (string, error) { return value, nil },
		StartWorker: func(func(context.Context)) bool { return false },
		AcquireReportLease: func(context.Context, string, int, time.Duration) (func(), bool, error) {
			return nil, false, ErrUnavailable
		},
		Mail: auth.New(repo, nil, nil), SanitizeNote: func(value string) string { return value }, PublicSiteURL: func() string { return "" },
	})
	if err != nil {
		t.Fatal(err)
	}
	return domain
}
