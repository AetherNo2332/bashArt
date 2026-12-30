package channeladmin

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/api/contracttest"
)

type fakeMediaSource struct {
	ref         api.LogMediaRef
	data        []byte
	locateErr   error
	readErr     error
	locateCalls int
	readCalls   int
}

func (f *fakeMediaSource) LocateLogMedia(_ context.Context, _ api.ApiCallLog) (api.LogMediaRef, error) {
	f.locateCalls++
	if f.locateErr != nil {
		return api.LogMediaRef{}, f.locateErr
	}
	return f.ref, nil
}

func (f *fakeMediaSource) ReadLogMedia(_ context.Context, _ api.LogMediaRef) ([]byte, error) {
	f.readCalls++
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.data, nil
}

// analyticsMemory wraps the in-memory store with the narrow analytics port so
// the module's type assertion succeeds.
type analyticsMemory struct {
	*contracttest.Memory
	gotFilter api.CallLogQuery
	out       api.CallLogAnalytics
}

func (a *analyticsMemory) CallLogAnalytics(_ context.Context, filter api.CallLogQuery) (api.CallLogAnalytics, error) {
	a.gotFilter = filter
	return a.out, nil
}

func TestModule_CallLogByIDBackfillsMediaProjection(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	if err := memory.InsertCallLog(ctx, api.ApiCallLog{ID: "cl1", UserID: "u1", Model: "m1", Capability: "image", Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	media := &fakeMediaSource{ref: api.LogMediaRef{ResourceID: "r1", Kind: "image", Name: "cat.png", MimeType: "image/png"}}
	deps := memory.Deps()
	deps.Media = media
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := module.CallLogByID(ctx, "cl1")
	if err != nil {
		t.Fatal(err)
	}
	if detail.MediaResourceID != "r1" || detail.MediaKind != "image" || detail.MediaName != "cat.png" {
		t.Fatalf("media projection = %+v", detail)
	}
	if media.locateCalls != 1 {
		t.Fatalf("locate calls = %d, want 1", media.locateCalls)
	}
}

func TestModule_CallLogByIDMediaLocateFailureIsBestEffort(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	if err := memory.InsertCallLog(ctx, api.ApiCallLog{ID: "cl1", UserID: "u1", Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	media := &fakeMediaSource{locateErr: api.ErrNotFound}
	deps := memory.Deps()
	deps.Media = media
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := module.CallLogByID(ctx, "cl1")
	if err != nil {
		t.Fatalf("detail must still succeed when locate fails: %v", err)
	}
	if detail.MediaResourceID != "" || detail.MediaKind != "" || detail.MediaName != "" {
		t.Fatalf("media fields must stay empty: %+v", detail)
	}
}

func TestModule_CallLogMediaHappyPath(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	if err := memory.InsertCallLog(ctx, api.ApiCallLog{ID: "cl1", UserID: "u1", Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	media := &fakeMediaSource{
		ref:  api.LogMediaRef{ResourceID: "r1", Kind: "video", Name: "clip.mp4", MimeType: "video/mp4", UserID: "u1"},
		data: []byte("bytes"),
	}
	deps := memory.Deps()
	deps.Media = media
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	meta, data, err := module.CallLogMedia(ctx, "cl1")
	if err != nil {
		t.Fatal(err)
	}
	if meta.Kind != "video" || meta.Name != "clip.mp4" || meta.MimeType != "video/mp4" || string(data) != "bytes" {
		t.Fatalf("media = %+v", meta)
	}
	if media.readCalls != 1 {
		t.Fatalf("read calls = %d, want 1", media.readCalls)
	}
}

func TestModule_CallLogMediaNilSourceFailsClosed(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	if err := memory.InsertCallLog(ctx, api.ApiCallLog{ID: "cl1", Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := module.CallLogMedia(ctx, "cl1"); !errors.Is(err, api.ErrOutboundUnavailable) {
		t.Fatalf("nil media source = %v, want ErrOutboundUnavailable", err)
	}
}

func TestModule_CallLogAnalyticsDefaultsWindow(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	analytics := &analyticsMemory{Memory: memory}
	deps := memory.Deps()
	deps.Store = analytics
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.CallLogAnalytics(ctx, api.CallLogQuery{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if !analytics.gotFilter.To.Equal(now) {
		t.Fatalf("default To = %v, want %v", analytics.gotFilter.To, now)
	}
	if want := now.Add(-30 * 24 * time.Hour); !analytics.gotFilter.From.Equal(want) {
		t.Fatalf("default From = %v, want %v", analytics.gotFilter.From, want)
	}
}

func TestModule_CallLogAnalyticsRejectsInvalidWindow(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	analytics := &analyticsMemory{Memory: memory}
	deps := memory.Deps()
	deps.Store = analytics
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if _, err := module.CallLogAnalytics(ctx, api.CallLogQuery{From: now, To: now.Add(-time.Hour)}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("from>to = %v, want ErrInvalidCallLog", err)
	}
	if _, err := module.CallLogAnalytics(ctx, api.CallLogQuery{From: now, To: now.Add(400 * 24 * time.Hour)}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("span>366d = %v, want ErrInvalidCallLog", err)
	}
	if !analytics.gotFilter.From.IsZero() {
		t.Fatal("store must not be called for an invalid window")
	}
}

func TestModule_CallLogAnalyticsStoreNotWiredFailsClosed(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	_, err = module.CallLogAnalytics(ctx, api.CallLogQuery{})
	if !errors.Is(err, api.ErrOutboundUnavailable) {
		t.Fatalf("non-analytics store = %v, want ErrOutboundUnavailable", err)
	}
}
