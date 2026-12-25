package resourceref

import (
	"context"
	"errors"
	"testing"
)

type fakeSource struct {
	referenced bool
	err        error
	seen       string
	calls      int
}

func (f *fakeSource) ResourceReferenced(_ context.Context, resourceID string) (bool, error) {
	f.calls++
	f.seen = resourceID
	return f.referenced, f.err
}

func newTestProjection(t *testing.T, source *fakeSource) *T {
	t.Helper()
	projection, err := New(Deps{Source: source})
	if err != nil {
		t.Fatalf("new projection: %v", err)
	}
	return projection
}

func TestResourceReferenced_AnswersTheStoredProjection(t *testing.T) {
	source := &fakeSource{referenced: true}
	projection := newTestProjection(t, source)

	referenced, err := projection.ResourceReferenced(context.Background(), "  res-1  ")
	if err != nil {
		t.Fatalf("reference check: %v", err)
	}
	if !referenced {
		t.Fatal("referenced = false, want true")
	}
	if source.seen != "res-1" {
		t.Fatalf("source saw %q, want the trimmed id", source.seen)
	}
}

func TestResourceReferenced_BlankIDIsNotAReference(t *testing.T) {
	source := &fakeSource{referenced: true}
	projection := newTestProjection(t, source)

	referenced, err := projection.ResourceReferenced(context.Background(), "   ")
	if err != nil || referenced {
		t.Fatalf("blank id = %v %v, want false nil", referenced, err)
	}
	if source.calls != 0 {
		t.Fatalf("source calls = %d, want 0", source.calls)
	}
}

func TestResourceReferenced_ReturnsAReadErrorSoDeletionFailsClosed(t *testing.T) {
	source := &fakeSource{err: errors.New("table unreadable")}
	projection := newTestProjection(t, source)

	if _, err := projection.ResourceReferenced(context.Background(), "res-1"); err == nil {
		t.Fatal("err = nil, want the read error to surface")
	}
}

func TestNew_RequiresTheSourcePort(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("New without a source must fail")
	}
}
