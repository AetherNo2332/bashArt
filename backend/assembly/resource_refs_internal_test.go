package assembly

import (
	"context"
	"errors"
	"testing"
)

type stubReferenceCheck struct {
	referenced bool
	err        error
	calls      int
}

func (s *stubReferenceCheck) ResourceReferenced(_ context.Context, _ string) (bool, error) {
	s.calls++
	return s.referenced, s.err
}

func TestResourceReferences_ComposesCanvasAndDramaFailClosed(t *testing.T) {
	ctx := context.Background()
	if _, err := newResourceReferences(nil); err == nil {
		t.Fatal("default checker without canvas must fail closed")
	}
	var nilChecker *resourceReferences
	if referenced, err := nilChecker.Referenced(ctx, "res-1"); err == nil || referenced {
		t.Fatalf("nil checker = %v, %v; want error (fail-closed)", referenced, err)
	}

	canvas := &stubReferenceCheck{referenced: true}
	drama := &stubReferenceCheck{referenced: true}
	checker, err := newResourceReferences(canvas)
	if err != nil {
		t.Fatalf("new checker: %v", err)
	}
	checker.attachDrama(drama)
	if referenced, err := checker.Referenced(ctx, "res-1"); err != nil || !referenced {
		t.Fatalf("canvas reference = %v, %v; want true", referenced, err)
	}
	if drama.calls != 0 {
		t.Fatalf("drama called %d times after canvas already answered true", drama.calls)
	}

	canvas.referenced = false
	if referenced, err := checker.Referenced(ctx, "res-2"); err != nil || !referenced {
		t.Fatalf("drama reference = %v, %v; want true", referenced, err)
	}
	if drama.calls != 1 {
		t.Fatalf("drama calls = %d, want 1", drama.calls)
	}

	canvasErr := errors.New("canvas projection unavailable")
	canvas.err = canvasErr
	canvas.referenced = false
	drama.calls = 0
	if referenced, err := checker.Referenced(ctx, "res-3"); !errors.Is(err, canvasErr) || referenced {
		t.Fatalf("canvas error = %v, %v; want the original error and false", referenced, err)
	}
	if drama.calls != 0 {
		t.Fatalf("drama must not be consulted after a canvas error (drama calls=%d)", drama.calls)
	}

	dramaErr := errors.New("drama projection unavailable")
	canvas.err = nil
	drama.err = dramaErr
	if referenced, err := checker.Referenced(ctx, "res-4"); !errors.Is(err, dramaErr) || referenced {
		t.Fatalf("drama error = %v, %v; want the original error and false", referenced, err)
	}
}
