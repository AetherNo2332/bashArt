package timelinestore

import (
	"errors"
	"fmt"
	"testing"

	"yingce/backend/internal/repository"
	timelineapp "yingce/backend/internal/timeline/application"
)

func TestTimelineStoreErrorMapsTaskStateConflict(t *testing.T) {
	cause := fmt.Errorf("save completion: %w", repository.ErrTaskStateConflict)
	mapped := timelineStoreError(cause)
	if !errors.Is(mapped, timelineapp.ErrTaskStateConflict) {
		t.Fatalf("mapped error = %v, want ErrTaskStateConflict", mapped)
	}
	if !errors.Is(mapped, cause) {
		t.Fatalf("mapped error lost cause: %v", mapped)
	}
}

func TestTimelineStoreErrorPassesThrough(t *testing.T) {
	if err := timelineStoreError(nil); err != nil {
		t.Fatalf("nil error = %v, want nil", err)
	}
	unrelated := errors.New("database offline")
	if got := timelineStoreError(unrelated); got != unrelated {
		t.Fatalf("unrelated error = %v, want the original error", got)
	}
}
