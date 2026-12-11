package eventsync

import (
	"context"
	"errors"
	"testing"
)

// fakeLog 只证明门面是纯接口：任何域都能注入自己的只读适配器。
type fakeLog struct {
	page      Page
	watermark Watermark
	snapshot  Snapshot
	err       error
}

func (f *fakeLog) ReadAfter(_ context.Context, _ ReadQuery) (Page, error) {
	return f.page, f.err
}

func (f *fakeLog) Head(_ context.Context, _ ScopeKey) (Watermark, error) {
	return f.watermark, f.err
}

func (f *fakeLog) Snapshot(_ context.Context, _ SnapshotQuery) (Snapshot, error) {
	return f.snapshot, f.err
}

var _ Log = (*fakeLog)(nil)

func TestLogIsReadOnlyInjectionPoint(t *testing.T) {
	wantErr := errors.New("boom")
	log := &fakeLog{err: wantErr}
	if _, err := log.ReadAfter(context.Background(), ReadQuery{Key: ScopeKeyFor("u", "canvas", "c1", "e1")}); !errors.Is(err, wantErr) {
		t.Fatalf("ReadAfter error = %v, want %v", err, wantErr)
	}
	if _, err := log.Head(context.Background(), ScopeKey("key")); !errors.Is(err, wantErr) {
		t.Fatalf("Head error = %v, want %v", err, wantErr)
	}
	if _, err := log.Snapshot(context.Background(), SnapshotQuery{}); !errors.Is(err, wantErr) {
		t.Fatalf("Snapshot error = %v, want %v", err, wantErr)
	}
}
