package librarystore

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	libraryapp "yingce/backend/internal/assets/library/application"
	"yingce/backend/internal/repository"
)

func TestLibraryErrorExposesNotFound(t *testing.T) {
	cause := fmt.Errorf("asset folder lookup: %w", gorm.ErrRecordNotFound)
	mapped := libraryError(cause)
	if !errors.Is(mapped, libraryapp.ErrNotFound) {
		t.Fatalf("mapped = %v, want ErrNotFound", mapped)
	}
	if !errors.Is(mapped, gorm.ErrRecordNotFound) || !errors.Is(mapped, cause) {
		t.Fatalf("mapping lost cause: %v", mapped)
	}
	if mapped.Error() != cause.Error() {
		t.Fatalf("error text = %q, want %q", mapped.Error(), cause.Error())
	}
}

func TestLibraryErrorPassesThrough(t *testing.T) {
	if got := libraryError(nil); got != nil {
		t.Fatalf("nil error = %v, want nil", got)
	}
	unrelated := errors.New("database offline")
	if got := libraryError(unrelated); got != unrelated {
		t.Fatalf("unrelated error = %v, want the original error", got)
	}
}

func TestFacetsPreserveOrderAndCounts(t *testing.T) {
	rows := []repository.UserAssetFacetRow{{Key: "image", Count: 3}, {Key: "video", Count: 1}}
	got := facets(rows)
	if len(got) != 2 || got[0].Key != "image" || got[0].Count != 3 || got[1].Key != "video" || got[1].Count != 1 {
		t.Fatalf("facets = %+v", got)
	}
	if empty := facets(nil); empty == nil || len(empty) != 0 {
		t.Fatalf("nil rows = %+v, want an empty non-nil slice", empty)
	}
}
