package bootstrap

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	projectapp "yingce/backend/internal/project/application"
	projectstore "yingce/backend/internal/project/store"
)

type projectStorageFailure struct{ detail string }

func (e *projectStorageFailure) Error() string { return e.detail }

func TestProjectStorageMappingPreservesErrorChain(t *testing.T) {
	detail := &projectStorageFailure{detail: "original storage detail"}
	cause := errors.Join(detail, fmt.Errorf("lookup: %w", gorm.ErrRecordNotFound))
	mapped := projectstore.Error(cause)
	if mapped.Error() != cause.Error() {
		t.Fatalf("changed message: %q", mapped)
	}
	if !errors.Is(mapped, projectapp.ErrNotFound) || !errors.Is(mapped, gorm.ErrRecordNotFound) {
		t.Fatal("lost sentinel identity")
	}
	var found *projectStorageFailure
	if !errors.As(mapped, &found) || found != detail {
		t.Fatal("lost original error type")
	}
	if errors.Unwrap(mapped) != cause {
		t.Fatal("lost direct cause")
	}
}
