package store

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	catalogapp "yingce/backend/internal/ecommercecatalog/application"
	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/repository"
)

func TestMapErrorPreservesBothNotFoundOwners(t *testing.T) {
	mapped := MapError(gorm.ErrRecordNotFound)
	for _, target := range []error{gorm.ErrRecordNotFound, catalogapp.ErrNotFound, ecommerceknowledge.ErrNotFound} {
		if !errors.Is(mapped, target) {
			t.Fatalf("mapped not-found lost %v: %v", target, mapped)
		}
	}
	if errors.Is(mapped, catalogapp.ErrRoundConflict) {
		t.Fatalf("not-found mapped to unrelated owner errors: %v", mapped)
	}
}

func TestMapErrorMapsCatalogSentinels(t *testing.T) {
	tests := []struct {
		name  string
		cause error
		want  error
	}{
		{"round conflict", repository.ErrEcommerceRoundConflict, catalogapp.ErrRoundConflict},
		{"project selection", repository.ErrEcommerceProjectSelectionChanged, catalogapp.ErrProjectSelectionChanged},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cause := fmt.Errorf("%s: %w", tt.name, tt.cause)
			mapped := MapError(cause)
			if !errors.Is(mapped, tt.want) || !errors.Is(mapped, cause) {
				t.Fatalf("mapped error = %v, want %v with cause", mapped, tt.want)
			}
		})
	}
	unrelated := errors.New("database offline")
	if got := MapError(unrelated); got != unrelated {
		t.Fatalf("unrelated error changed: %v", got)
	}
	if MapError(nil) != nil {
		t.Fatal("nil error changed")
	}
}
