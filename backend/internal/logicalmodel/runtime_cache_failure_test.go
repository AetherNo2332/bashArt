package logicalmodel

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

// Only LogicalModels is reached on a failed initial load. Embedding the port
// makes any accidental extra store access fail rather than silently succeed.
type outageModelStore struct {
	StorePort
	err     error
	queries atomic.Int32
}

func (s *outageModelStore) LogicalModels(context.Context, bool) ([]model.LogicalModel, error) {
	s.queries.Add(1)
	return nil, s.err
}

type emptyModelVersionCache struct{}

func (emptyModelVersionCache) Get(ctx context.Context, _ string, load func(context.Context) (int64, int, error)) (int64, error) {
	v, _, err := load(ctx)
	return v, err
}
func (emptyModelVersionCache) Clear()             {}
func (emptyModelVersionCache) ClearAndCount() int { return 0 }

func TestRouteCatalogFailureStormAndInvalidatedStaleSnapshot(t *testing.T) {
	wantErr := errors.New("injected database outage")
	store := &outageModelStore{err: wantErr}
	runtime := &Runtime{repo: runtimeStore{port: store, ctx: context.Background()}, routeVersionReadCache: emptyModelVersionCache{}, routeCatalogTTL: time.Second, routeCatalogMaxStale: time.Minute}
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := runtime.routeCatalogSnapshot(); !errors.Is(err, wantErr) {
				t.Errorf("outage error lost: %v", err)
			}
		}()
	}
	wg.Wait()
	if store.queries.Load() != 1 {
		t.Fatalf("failure storm retried store %d times", store.queries.Load())
	}
	runtime.routeCatalog = &routeCatalogSnapshot{LoadedAt: time.Now().Add(-2 * time.Second), CatalogVersion: 0}
	if _, err := runtime.routeCatalogSnapshot(); err != nil {
		t.Fatalf("same-version fallback lost: %v", err)
	}
	runtime.routeCatalogVersion = 1
	if _, err := runtime.routeCatalogSnapshot(); !errors.Is(err, wantErr) {
		t.Fatal("invalidated version served stale")
	}
	runtime.invalidateRouteCatalog()
	if _, err := runtime.routeCatalogSnapshot(); !errors.Is(err, wantErr) {
		t.Fatal(err)
	}
	if store.queries.Load() != 2 {
		t.Fatal("invalidation failed to reset refresh cooldown")
	}
}
