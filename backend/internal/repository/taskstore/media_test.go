package taskstore

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

func TestMediaErrorMappings(t *testing.T) {
	tests := []struct {
		name  string
		cause error
		want  error
	}{
		{"record not found", gorm.ErrRecordNotFound, taskapp.ErrMediaNotFound},
		{"state conflict", repository.ErrTaskStateConflict, taskapp.ErrMediaStateConflict},
		{"provider recovery conflict", repository.ErrTaskProviderRecoveryConflict, taskapp.ErrProviderRecoveryConflict},
		{"media cleaned", repository.ErrTaskMediaCleaned, taskapp.ErrMediaCleaned},
		{"still referenced", repository.ErrResourceCleanupStillReferenced, taskapp.ErrMediaStillReferenced},
		{"cleanup changed", repository.ErrResourceCleanupSetChanged, taskapp.ErrMediaCleanupChanged},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cause := fmt.Errorf("%s: %w", tt.name, tt.cause)
			mapped := mediaError(cause)
			if !errors.Is(mapped, tt.want) {
				t.Fatalf("mapped error = %v, want %v", mapped, tt.want)
			}
			if !errors.Is(mapped, cause) {
				t.Fatalf("mapped error lost cause: %v", mapped)
			}
		})
	}
}

func TestMediaErrorPassesThrough(t *testing.T) {
	if err := mediaError(nil); err != nil {
		t.Fatalf("nil error = %v, want nil", err)
	}
	unrelated := errors.New("database offline")
	if got := mediaError(unrelated); got != unrelated {
		t.Fatalf("unrelated error = %v, want the original error", got)
	}
}

func TestWrapError(t *testing.T) {
	if err := WrapError(nil, taskapp.ErrMediaBillingReview); err != nil {
		t.Fatalf("nil error = %v, want nil", err)
	}
	base := errors.New("billing review")
	wrapped := WrapError(base, taskapp.ErrMediaBillingReview)
	if !errors.Is(wrapped, taskapp.ErrMediaBillingReview) {
		t.Fatalf("wrapped error = %v, want ErrMediaBillingReview", wrapped)
	}
	if !errors.Is(wrapped, base) {
		t.Fatalf("wrapped error lost cause: %v", wrapped)
	}
}
