package paymentstore

import (
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
)

// mappedError keeps the persistence error text and unwrap chain while exposing
// the payment sentinel through errors.Is.
type mappedError struct {
	cause  error
	target error
}

func (e *mappedError) Error() string        { return e.cause.Error() }
func (e *mappedError) Unwrap() error        { return e.cause }
func (e *mappedError) Is(target error) bool { return target == e.target }

// MapError exposes payment sentinels for repository write and read failures.
func MapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return &mappedError{cause: err, target: payment.ErrNotFound}
	case errors.Is(err, repository.ErrPaymentEvidenceMismatch):
		return &mappedError{cause: err, target: payment.ErrEvidenceMismatch}
	case errors.Is(err, repository.ErrPaymentOrderStateConflict):
		return &mappedError{cause: err, target: payment.ErrOrderStateConflict}
	case errors.Is(err, repository.ErrPaymentTradeNoConflict):
		return &mappedError{cause: err, target: payment.ErrTradeNoConflict}
	case errors.Is(err, repository.ErrPaymentCreditOverflow):
		return &mappedError{cause: err, target: payment.ErrCreditOverflow}
	case errors.Is(err, repository.ErrTopupUnavailable):
		return &mappedError{cause: err, target: payment.ErrTopupUnavailable}
	case errors.Is(err, repository.ErrPaymentReconciliationRunning):
		return &mappedError{cause: err, target: payment.ErrReconciliationRunning}
	default:
		return err
	}
}

// ExportError preserves legacy errors.Is at external consumers; domain logic
// uses its own sentinels. App errors and nil pass through unchanged.
func ExportError(err error) error {
	var appErr *kernel.AppError
	if err == nil || errors.As(err, &appErr) {
		return err
	}
	switch {
	case errors.Is(err, payment.ErrEvidenceMismatch):
		if errors.Is(err, repository.ErrPaymentEvidenceMismatch) {
			return err
		}
		return &mappedError{cause: err, target: repository.ErrPaymentEvidenceMismatch}
	case errors.Is(err, payment.ErrOrderStateConflict):
		if errors.Is(err, repository.ErrPaymentOrderStateConflict) {
			return err
		}
		return &mappedError{cause: err, target: repository.ErrPaymentOrderStateConflict}
	case errors.Is(err, payment.ErrTradeNoConflict):
		if errors.Is(err, repository.ErrPaymentTradeNoConflict) {
			return err
		}
		return &mappedError{cause: err, target: repository.ErrPaymentTradeNoConflict}
	case errors.Is(err, payment.ErrCreditOverflow):
		if errors.Is(err, repository.ErrPaymentCreditOverflow) {
			return err
		}
		return &mappedError{cause: err, target: repository.ErrPaymentCreditOverflow}
	default:
		return err
	}
}
