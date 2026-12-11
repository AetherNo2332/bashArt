package paymentstore

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
)

type storeProbeError struct{ cause error }

func (e *storeProbeError) Error() string { return "store detail: " + e.cause.Error() }
func (e *storeProbeError) Unwrap() error { return e.cause }

func TestMapErrorPreservesDomainAndExternalMeaning(t *testing.T) {
	pairs := [][2]error{{gorm.ErrRecordNotFound, payment.ErrNotFound}, {repository.ErrPaymentEvidenceMismatch, payment.ErrEvidenceMismatch}, {repository.ErrPaymentOrderStateConflict, payment.ErrOrderStateConflict}, {repository.ErrPaymentTradeNoConflict, payment.ErrTradeNoConflict}, {repository.ErrPaymentCreditOverflow, payment.ErrCreditOverflow}, {repository.ErrTopupUnavailable, payment.ErrTopupUnavailable}, {repository.ErrPaymentReconciliationRunning, payment.ErrReconciliationRunning}}
	for _, pair := range pairs {
		original := &storeProbeError{cause: fmt.Errorf("repository operation: %w", pair[0])}
		mapped := MapError(original)
		if mapped.Error() != original.Error() || errors.Unwrap(mapped) != original {
			t.Fatalf("changed error text/unwrap: %v", mapped)
		}
		if !errors.Is(mapped, pair[0]) || !errors.Is(mapped, pair[1]) || !errors.Is(mapped, original) {
			t.Fatalf("lost inbound chain %v: %v", pair, mapped)
		}
		var detail *storeProbeError
		if !errors.As(mapped, &detail) || detail != original {
			t.Fatalf("lost inbound error detail: %v", mapped)
		}
		exported := ExportError(mapped)
		if !errors.Is(exported, pair[0]) || !errors.Is(exported, pair[1]) || !errors.Is(exported, original) {
			t.Fatalf("lost roundtrip chain %v: %v", pair, exported)
		}
		detail = nil
		if !errors.As(exported, &detail) || detail != original {
			t.Fatalf("lost roundtrip error detail: %v", exported)
		}
	}
	for _, pair := range pairs[1:5] {
		original := fmt.Errorf("payment operation: %w", pair[1])
		exported := ExportError(original)
		if exported.Error() != original.Error() || errors.Unwrap(exported) != original {
			t.Fatalf("changed outbound text/unwrap: %v", exported)
		}
		if !errors.Is(exported, pair[0]) || !errors.Is(exported, pair[1]) || !errors.Is(exported, original) {
			t.Fatalf("lost outbound chain %v: %v", pair, exported)
		}
	}
	unknown := errors.New("unmapped store failure")
	if MapError(nil) != nil || ExportError(nil) != nil {
		t.Fatal("nil error changed")
	}
	if MapError(unknown) != unknown || ExportError(unknown) != unknown {
		t.Fatal("unmapped error changed")
	}
}
