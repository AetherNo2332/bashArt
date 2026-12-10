package logicalmodel

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/platform"
)

// The three model-cache entries formerly asserted through app's private state
// now belong to this runtime. Exercise the actual bounded cache and clear path.
func TestAdminClearModelCachesResetsVersionHealthAndCatalog(t *testing.T) {
	cache := platform.NewBoundedReadCache[string, int64](1, 1024, 1, time.Hour)
	if _, err := cache.Get(context.Background(), "route-version", func(context.Context) (int64, int, error) {
		return 7, 256, nil
	}); err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{
		routeVersionReadCache:    cache,
		routeHealthBlocked:       map[string]time.Time{"route-1": time.Now().Add(time.Minute)},
		routeCatalog:             &routeCatalogSnapshot{},
		routeCatalogVersion:      7,
		routeCatalogRetryAt:      time.Now().Add(time.Minute),
		routeCatalogRefreshError: errors.New("cached refresh failure"),
	}
	if count := runtime.ClearModelCaches(); count != 3 {
		t.Fatalf("memory entries = %d, want 3", count)
	}
	if runtime.routeCatalog != nil || runtime.routeCatalogVersion != 0 || !runtime.routeCatalogRetryAt.IsZero() || runtime.routeCatalogRefreshError != nil || len(runtime.routeHealthBlocked) != 0 {
		t.Fatal("route caches were not reset")
	}
	if remaining := runtime.ClearModelCaches(); remaining != 0 {
		t.Fatalf("repeat clear = %d, want 0", remaining)
	}
}
