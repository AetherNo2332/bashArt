package store

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
)

var errUnrelated = errors.New("unrelated")

func TestMapErrorMapsStorageSentinels(t *testing.T) {
	tests := []struct {
		name  string
		cause error
		want  error
	}{
		{"record not found", gorm.ErrRecordNotFound, storage.ErrNotFound},
		{"storage grant missing", repository.ErrStorageGrantNotFound, storage.ErrStorageGrantNotFound},
		{"upload session limit", repository.ErrUploadSessionLimit, storage.ErrUploadSessionLimit},
		{"upload storage limit", repository.ErrUploadStorageLimit, storage.ErrUploadStorageLimit},
		{"daily upload limit", repository.ErrDailyUploadLimitExceeded, storage.ErrDailyUploadLimitExceeded},
		{"reservation expired", repository.ErrUploadReservationExpired, storage.ErrUploadReservationExpired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cause := fmt.Errorf("%s: %w", tt.name, tt.cause)
			mapped := MapError(cause)
			if mapped.Error() != cause.Error() {
				t.Fatalf("error text = %q, want %q", mapped.Error(), cause.Error())
			}
			if !errors.Is(mapped, tt.want) {
				t.Fatalf("mapped error = %v, want %v", mapped, tt.want)
			}
			if !errors.Is(mapped, cause) {
				t.Fatalf("mapped error lost cause: %v", mapped)
			}
			var typed *mappedError
			if !errors.As(mapped, &typed) {
				t.Fatal("mapped error is not *mappedError")
			}
			if !typed.Is(tt.want) {
				t.Fatalf("direct Is(%v) is false", tt.want)
			}
			if errors.Is(mapped, errUnrelated) {
				t.Fatal("mapped error matched an unrelated sentinel")
			}
		})
	}
}

func TestMapErrorKeepsTableOrder(t *testing.T) {
	mapped := MapError(multiMatchError{})
	var typed *mappedError
	if !errors.As(mapped, &typed) {
		t.Fatal("multi-match error was not mapped")
	}
	if !typed.Is(storage.ErrNotFound) {
		t.Fatal("record-not-found entry must win the table order")
	}
	if typed.Is(storage.ErrStorageGrantNotFound) {
		t.Fatal("mapping order changed")
	}
}

type multiMatchError struct{}

func (multiMatchError) Error() string { return "multiple sentinels" }
func (multiMatchError) Is(target error) bool {
	return target == gorm.ErrRecordNotFound || target == repository.ErrStorageGrantNotFound
}

func TestMapErrorPassesThrough(t *testing.T) {
	if err := MapError(nil); err != nil {
		t.Fatalf("nil error = %v, want nil", err)
	}
	unrelated := errors.New("database offline")
	if got := MapError(unrelated); got != unrelated {
		t.Fatalf("unrelated error = %v, want the original error", got)
	}
}
