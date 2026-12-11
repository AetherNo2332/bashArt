package accessstore

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/repository"
)

func TestGroupErrorMapsRecordNotFound(t *testing.T) {
	cause := fmt.Errorf("lookup group: %w", gorm.ErrRecordNotFound)
	mapped := groupError(cause)
	if !errors.Is(mapped, modelaccess.ErrGroupNotFound) {
		t.Fatalf("record-not-found mapping = %v, want ErrGroupNotFound", mapped)
	}
	if !errors.Is(mapped, gorm.ErrRecordNotFound) || !errors.Is(mapped, cause) {
		t.Fatalf("record-not-found mapping lost cause: %v", mapped)
	}
}

func TestGroupErrorMapsGroupInUse(t *testing.T) {
	cause := fmt.Errorf("delete group: %w", repository.ErrUserGroupInUse)
	mapped := groupError(cause)
	if !errors.Is(mapped, modelaccess.ErrGroupInUse) {
		t.Fatalf("in-use mapping = %v, want ErrGroupInUse", mapped)
	}
	if !errors.Is(mapped, repository.ErrUserGroupInUse) || !errors.Is(mapped, cause) {
		t.Fatalf("in-use mapping lost cause: %v", mapped)
	}
}

func TestGroupErrorPassesThrough(t *testing.T) {
	if err := groupError(nil); err != nil {
		t.Fatalf("nil error = %v, want nil", err)
	}
	unrelated := errors.New("database offline")
	if got := groupError(unrelated); got != unrelated {
		t.Fatalf("unrelated error = %v, want the original error", got)
	}
}
