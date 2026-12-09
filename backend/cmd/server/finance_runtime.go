package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
)

// financeStore preserves the repository's atomic operations and state fences.
type financeStore struct{ *repository.Repository }

var _ billing.FinanceStore = (*financeStore)(nil)
var _ billing.AutoRefundStore = (*financeStore)(nil)
var _ billing.ConsumptionStore = (*financeStore)(nil)

type financeMappedError struct {
	cause  error
	target error
}

func (e *financeMappedError) Error() string        { return e.cause.Error() }
func (e *financeMappedError) Unwrap() error        { return e.cause }
func (e *financeMappedError) Is(target error) bool { return target == e.target }

func mapFinanceError(err error) error {
	switch {
	case errors.Is(err, repository.ErrInsufficientCredits):
		return &financeMappedError{cause: err, target: billing.ErrInsufficientCredits}
	case errors.Is(err, repository.ErrRedeemCodeInvalid):
		return &financeMappedError{cause: err, target: billing.ErrRedeemCodeInvalid}
	default:
		return err
	}
}

func (s *financeStore) RedeemCode(userID, hash, ip string) (*model.CreditAccount, error) {
	account, err := s.Repository.RedeemCode(userID, hash, ip)
	return account, mapFinanceError(err)
}

func (s *financeStore) AdjustCredits(userID, actorID string, amount int64, note string) (*model.CreditAccount, error) {
	account, err := s.Repository.AdjustCredits(userID, actorID, amount, note)
	return account, mapFinanceError(err)
}

func (s *financeStore) ReserveBillingOrder(order *model.BillingOrder) error {
	return mapFinanceError(s.Repository.ReserveBillingOrder(order))
}

func (s *financeStore) AdminRedeemCodes(batchID, status string, limit, offset int) ([]billing.RedeemCodeRow, int64, error) {
	rows, total, err := s.Repository.AdminRedeemCodes(batchID, status, limit, offset)
	if err != nil {
		return nil, total, err
	}
	items := make([]billing.RedeemCodeRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, billing.RedeemCodeRow{
			ID: row.ID, CodeHash: row.CodeHash, CodeSuffix: row.CodeSuffix, Status: row.Status,
			RedeemedBy: row.RedeemedBy, RedeemedUsername: row.RedeemedUsername, RedeemedDisplayName: row.RedeemedDisplayName,
			RedeemedAt: row.RedeemedAt, RedeemedIP: row.RedeemedIP, ExpiresAt: row.ExpiresAt, AmountMicrocredits: row.AmountMicrocredits,
		})
	}
	return items, total, nil
}

func (s *financeStore) AutoRefundableBillingOrders(limit int, before *billing.AutoRefundCursor) ([]billing.AutoRefundCursor, error) {
	var cursor *repository.BillingAutoRefundCursor
	if before != nil {
		cursor = &repository.BillingAutoRefundCursor{CreatedAt: before.CreatedAt, ID: before.ID}
	}
	rows, err := s.Repository.AutoRefundableBillingOrders(limit, cursor)
	if err != nil {
		return nil, err
	}
	items := make([]billing.AutoRefundCursor, 0, len(rows))
	for _, row := range rows {
		items = append(items, billing.AutoRefundCursor{CreatedAt: row.CreatedAt, ID: row.ID})
	}
	return items, nil
}

func (s *financeStore) ConsumptionLedger(userID string, from, to time.Time) ([]billing.ConsumptionLedgerRow, error) {
	rows, err := s.Repository.ConsumptionLedger(userID, from, to)
	if err != nil {
		return nil, err
	}
	items := make([]billing.ConsumptionLedgerRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, billing.ConsumptionLedgerRow(row))
	}
	return items, nil
}

func newFinanceRuntime(repo *repository.Repository, svc *service.Service) (*billing.Application, error) {
	if repo == nil || svc == nil || svc.Platform() == nil || svc.Platform().Coordinator == nil || svc.Auth() == nil || svc.WorkerRuntime() == nil {
		return nil, billing.ErrUnavailable
	}
	store := &financeStore{Repository: repo}
	return billing.NewApplication(billing.ApplicationDeps{
		Store: store, Consumption: store,
		AutoRefundStore: func(ctx context.Context) billing.AutoRefundStore {
			return &financeStore{Repository: repo.WithContext(ctx)}
		},
		StaleReview: func(now time.Time, age time.Duration) (billing.StaleReviewSummary, error) {
			stats, err := repo.StaleBillingReviewStats(now, age)
			return billing.StaleReviewSummary{StaleOrders: stats.Total(), Reserved: stats.Reserved, Running: stats.Running, Uncertain: stats.Uncertain, Oldest: stats.Oldest}, err
		},
		Feature: svc.Platform(), RequireAdmin: svc.RequireAdmin,
		Audit: func(record billing.AuditRecord) error {
			event, err := channeladmin.NewAdminAuditEvent(record.Actor, record.Action, record.TargetType, record.TargetID, record.Summary, record.Metadata)
			if err != nil {
				return err
			}
			return repo.AppendAdminAudit(event)
		},
		EncryptSecret: svc.EncryptSettingSecret, DecryptSecret: svc.DecryptSettingSecret,
		StartWorker:        svc.WorkerRuntime().GoLoop,
		AcquireReportLease: svc.Platform().Coordinator.Acquire,
		Mail:               svc.Auth(), SanitizeNote: taskmod.UserFacingError, PublicSiteURL: financePublicSiteURL,
	})
}

func financePublicSiteURL() string {
	raw := strings.TrimRight(strings.TrimSpace(os.Getenv("CANVAS_PUBLIC_BASE_URL")), "/")
	parsed, err := url.Parse(raw)
	if raw == "" || err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return ""
	}
	return raw
}
