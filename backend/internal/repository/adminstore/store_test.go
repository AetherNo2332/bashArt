package adminstore

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/channeladmin/accounts"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills/defaults"
)

func TestMapNotFoundExposesDomainSentinel(t *testing.T) {
	cause := fmt.Errorf("lookup admin row: %w", gorm.ErrRecordNotFound)
	mapped := mapNotFound(cause, defaults.ErrNotFound)
	if !errors.Is(mapped, defaults.ErrNotFound) {
		t.Fatalf("record-not-found mapping = %v, want defaults.ErrNotFound", mapped)
	}
	if !errors.Is(mapped, gorm.ErrRecordNotFound) || !errors.Is(mapped, cause) {
		t.Fatalf("record-not-found mapping lost cause: %v", mapped)
	}
}

func TestMapBoundaryKeepsSourceAndTarget(t *testing.T) {
	cause := fmt.Errorf("bulk disable: %w", repository.ErrBulkLastActiveAdmin)
	mapped := mapBoundary(cause, []boundaryPair{{repository.ErrBulkUserNotFound, accounts.ErrBulkUserNotFound}, {repository.ErrBulkLastActiveAdmin, accounts.ErrBulkLastActiveAdmin}})
	if !errors.Is(mapped, accounts.ErrBulkLastActiveAdmin) {
		t.Fatalf("bulk mapping = %v, want accounts.ErrBulkLastActiveAdmin", mapped)
	}
	if !errors.Is(mapped, repository.ErrBulkLastActiveAdmin) || !errors.Is(mapped, cause) {
		t.Fatalf("bulk mapping lost cause: %v", mapped)
	}
}

func TestMapNotFoundPassesThrough(t *testing.T) {
	if err := mapNotFound(nil, defaults.ErrNotFound); err != nil {
		t.Fatalf("nil error = %v, want nil", err)
	}
	unrelated := errors.New("database offline")
	if got := mapNotFound(unrelated, defaults.ErrNotFound); got != unrelated {
		t.Fatalf("unrelated error = %v, want the original error", got)
	}
}
