package appearancestore

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/appearance"
)

func TestAppearanceErrorMapsRecordNotFound(t *testing.T) {
	cause := fmt.Errorf("lookup appearance setting: %w", gorm.ErrRecordNotFound)
	mapped := appearanceError(cause)
	if !errors.Is(mapped, appearance.ErrRecordNotFound) {
		t.Fatalf("record-not-found mapping = %v, want ErrRecordNotFound", mapped)
	}
	if !errors.Is(mapped, gorm.ErrRecordNotFound) || !errors.Is(mapped, cause) {
		t.Fatalf("record-not-found mapping lost cause: %v", mapped)
	}
}

func TestAppearanceErrorPassesThrough(t *testing.T) {
	if err := appearanceError(nil); err != nil {
		t.Fatalf("nil error = %v, want nil", err)
	}
	unrelated := errors.New("database offline")
	if got := appearanceError(unrelated); got != unrelated {
		t.Fatalf("unrelated error = %v, want the original error", got)
	}
}
