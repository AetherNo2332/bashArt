package store

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/repository"
)

func TestErrorMapsSemanticsAndKeepsCause(t *testing.T) {
	cases := []struct {
		cause    error
		semantic error
	}{
		{gorm.ErrRecordNotFound, cpapp.ErrRunNotFound},
		{repository.ErrCreationConflict, cpapp.ErrCreationConflict},
		{repository.ErrInsufficientCredits, cpapp.ErrInsufficientCredits},
		{repository.ErrActiveTaskLimit, cpapp.ErrActiveTaskLimit},
		{repository.ErrLogicalModelUnavailable, cpapp.ErrLogicalModelUnavailable},
		{repository.ErrBillingChargeLimit, cpapp.ErrBillingChargeLimit},
	}
	for _, item := range cases {
		wrapped := Error(item.cause)
		if !errors.Is(wrapped, item.semantic) {
			t.Fatalf("mapped error %v does not match semantic %v", wrapped, item.semantic)
		}
		if !errors.Is(wrapped, item.cause) {
			t.Fatalf("mapped error %v lost cause %v", wrapped, item.cause)
		}
	}
	if err := Error(nil); err != nil {
		t.Fatalf("nil error mapped to %v", err)
	}
	plain := errors.New("plain")
	if got := Error(plain); got != plain {
		t.Fatalf("unrelated error changed: %v", got)
	}
}
