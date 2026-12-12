// Package financestore adapts repository finance persistence to the billing
// application store ports. It owns the persistence error mapping so the
// billing capability never imports repository or gorm.
package financestore

import (
	"errors"
	"time"

	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Store preserves the repository's atomic operations and state fences.
// The handle may be root or transaction scoped; callers own that choice.
type Store struct{ *repository.Repository }

var _ billing.FinanceStore = (*Store)(nil)
var _ billing.AutoRefundStore = (*Store)(nil)
var _ billing.ConsumptionStore = (*Store)(nil)

// New returns a store over repo, which must be non-nil and may be root or
// transaction scoped.
func New(repo *repository.Repository) *Store { return &Store{Repository: repo} }

type mappedError struct {
	cause  error
	target error
}

func (e *mappedError) Error() string        { return e.cause.Error() }
func (e *mappedError) Unwrap() error        { return e.cause }
func (e *mappedError) Is(target error) bool { return target == e.target }

func mapError(err error) error {
	switch {
	case errors.Is(err, repository.ErrInsufficientCredits):
		return &mappedError{cause: err, target: billing.ErrInsufficientCredits}
	case errors.Is(err, repository.ErrRedeemCodeInvalid):
		return &mappedError{cause: err, target: billing.ErrRedeemCodeInvalid}
	default:
		return err
	}
}

func (s *Store) RedeemCode(userID, hash, ip string) (*model.CreditAccount, error) {
	account, err := s.Repository.RedeemCode(userID, hash, ip)
	return account, mapError(err)
}

func (s *Store) AdjustCredits(userID, actorID string, amount int64, note string) (*model.CreditAccount, error) {
	account, err := s.Repository.AdjustCredits(userID, actorID, amount, note)
	return account, mapError(err)
}

func (s *Store) ReserveBillingOrder(order *model.BillingOrder) error {
	return mapError(s.Repository.ReserveBillingOrder(order))
}

func (s *Store) AdminRedeemCodes(batchID, status string, limit, offset int) ([]billing.RedeemCodeRow, int64, error) {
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

func (s *Store) AutoRefundableBillingOrders(limit int, before *billing.AutoRefundCursor) ([]billing.AutoRefundCursor, error) {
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

func (s *Store) ConsumptionLedger(userID string, from, to time.Time) ([]billing.ConsumptionLedgerRow, error) {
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
