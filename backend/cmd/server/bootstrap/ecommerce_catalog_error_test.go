package bootstrap

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	catalogapp "yingce/backend/internal/ecommercecatalog/application"
	"yingce/backend/internal/ecommerceknowledge"
)

func TestEcommerceCatalogStoreErrorPreservesBothNotFoundOwners(t *testing.T) {
	mapped := ecommerceCatalogStoreError(gorm.ErrRecordNotFound)
	for _, target := range []error{gorm.ErrRecordNotFound, catalogapp.ErrNotFound, ecommerceknowledge.ErrNotFound} {
		if !errors.Is(mapped, target) {
			t.Fatalf("mapped not-found lost %v: %v", target, mapped)
		}
	}
	if errors.Is(mapped, catalogapp.ErrRoundConflict) {
		t.Fatalf("not-found mapped to unrelated owner errors: %v", mapped)
	}
}
