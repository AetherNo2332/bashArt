package resourcestore

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
)

func TestMapErrorExposesResourceSentinel(t *testing.T) {
	cases := []struct {
		name   string
		source error
		target error
	}{
		{name: "record not found", source: gorm.ErrRecordNotFound, target: resource.ErrNotFound},
		{name: "storage record not found", source: storage.ErrNotFound, target: resource.ErrNotFound},
		{name: "history reference", source: repository.ErrCanvasHistoryResourceReferenced, target: resource.ErrHistoryReferenced},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cause := fmt.Errorf("resource read: %w", tc.source)
			mapped := MapError(cause)
			if !errors.Is(mapped, tc.target) {
				t.Fatalf("mapped = %v, want %v", mapped, tc.target)
			}
			if !errors.Is(mapped, tc.source) || !errors.Is(mapped, cause) {
				t.Fatalf("mapping lost cause: %v", mapped)
			}
			if mapped.Error() != cause.Error() {
				t.Fatalf("error text = %q, want %q", mapped.Error(), cause.Error())
			}
		})
	}
}

func TestMapErrorPassesThrough(t *testing.T) {
	if got := MapError(nil); got != nil {
		t.Fatalf("nil error = %v, want nil", got)
	}
	unrelated := errors.New("database offline")
	if got := MapError(unrelated); got != unrelated {
		t.Fatalf("unrelated error = %v, want the original error", got)
	}
}

func TestSaveReadyFailsClosedWithoutLimits(t *testing.T) {
	var nilStore *Store
	if err := nilStore.SaveReady(&model.Resource{}, ""); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("nil store = %v, want ErrUnavailable", err)
	}
	store := &Store{Repository: &repository.Repository{}}
	if err := store.SaveReady(&model.Resource{}, ""); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("nil limits = %v, want ErrUnavailable", err)
	}
}
