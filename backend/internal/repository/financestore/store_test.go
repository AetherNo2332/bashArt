package financestore

import (
	"errors"
	"fmt"
	"testing"

	"yingce/backend/internal/billing"
	"yingce/backend/internal/repository"
)

func TestMapErrorMapsFinanceSentinels(t *testing.T) {
	tests := []struct {
		name  string
		cause error
		want  error
	}{
		{"insufficient credits", repository.ErrInsufficientCredits, billing.ErrInsufficientCredits},
		{"invalid redeem code", repository.ErrRedeemCodeInvalid, billing.ErrRedeemCodeInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cause := fmt.Errorf("%s: %w", tt.name, tt.cause)
			mapped := mapError(cause)
			if !errors.Is(mapped, tt.want) {
				t.Fatalf("mapped error = %v, want %v", mapped, tt.want)
			}
			if !errors.Is(mapped, cause) {
				t.Fatalf("mapped error lost cause: %v", mapped)
			}
		})
	}
}

func TestMapErrorPassesThrough(t *testing.T) {
	if err := mapError(nil); err != nil {
		t.Fatalf("nil error = %v, want nil", err)
	}
	unrelated := errors.New("database offline")
	if got := mapError(unrelated); got != unrelated {
		t.Fatalf("unrelated error = %v, want the original error", got)
	}
}
