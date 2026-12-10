package geminicache

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

type memoryCacheStore struct {
	mu                      sync.Mutex
	row                     *model.CloudAgentGeminiCache
	finds, upserts, deletes int
}

func (s *memoryCacheStore) Find(_ context.Context, user, key string) (*model.CloudAgentGeminiCache, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finds++
	if s.row == nil || s.row.UserID != user || s.row.CacheKey != key {
		return nil, ErrNotFound
	}
	copy := *s.row
	return &copy, nil
}
func (s *memoryCacheStore) Upsert(_ context.Context, row *model.CloudAgentGeminiCache) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copy := *row
	s.row = &copy
	s.upserts++
	return nil
}
func (s *memoryCacheStore) DeleteIfResourceMatches(_ context.Context, user, key, name string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.row == nil || s.row.UserID != user || s.row.CacheKey != key || s.row.ResourceName != name {
		return false, nil
	}
	s.row = nil
	s.deletes++
	return true, nil
}
func cacheTestRequest(t *testing.T) (context.Context, Config, json.RawMessage) {
	t.Helper()
	ctx := generation.WithExecution(context.Background(), generation.ExecutionMetadata{UserID: "user"}, generation.Effects{})
	body := `{"systemInstruction":{"parts":[{"text":"` + strings.Repeat("long stable prompt ", 1200) + `"}],"integer":9007199254740993},"contents":[],"tools":[]}`
	return ctx, Config{InterfaceType: OfficialInterface, Model: "gemini-test", APIKey: "secret"}, json.RawMessage(`{"method":"POST","body":` + body + `,"files":[{"reference":{"metadata":{"big":9007199254740993}}}]}`)
}
func cacheTestOperations(t *testing.T, create *int) Operations {
	t.Helper()
	return Operations{
		Create: func(ctx context.Context, raw json.RawMessage) (CacheResponse, error) {
			(*create)++
			if generation.ExecutionRequestKind(ctx) != "cache-create" {
				t.Error("lost cache request kind")
			}
			if !strings.Contains(string(raw), "9007199254740993") {
				t.Error("stable integer lost precision")
			}
			return CacheResponse{Name: "cachedContents/cache-" + string(rune('0'+*create)), ExpireTime: "2099-01-01T00:00:00Z"}, nil
		},
		Delete: func(ctx context.Context, _ string) error {
			if generation.ExecutionRequestKind(ctx) != "cache-delete" {
				t.Error("lost cleanup kind")
			}
			return nil
		},
	}
}
func TestPrepareForcedRecheckPreservesFreshCacheAndRawIntegers(t *testing.T) {
	store := &memoryCacheStore{}
	r, err := NewRuntime(Dependencies{Store: store})
	if err != nil {
		t.Fatal(err)
	}
	ctx, config, raw := cacheTestRequest(t)
	original := string(raw)
	creates := 0
	ops := cacheTestOperations(t, &creates)
	prepared, used, err := r.Prepare(ctx, config, raw, false, ops)
	if err != nil || !used {
		t.Fatalf("prepare: %v %v", used, err)
	}
	if string(raw) != original {
		t.Fatal("mutated original")
	}
	if !strings.Contains(string(prepared), "9007199254740993") {
		t.Fatal("request metadata integer lost precision")
	}
	if _, used, err = r.Prepare(ctx, config, raw, true, ops); err != nil || !used {
		t.Fatalf("forced: %v %v", used, err)
	}
	if creates != 1 || store.deletes != 0 {
		t.Fatalf("fresh cache replaced: create=%d delete=%d", creates, store.deletes)
	}
	if len(r.locks) != 0 {
		t.Fatal("idle lock leaked")
	}
}
func TestExecuteRebuildsStaleCacheOnce(t *testing.T) {
	store := &memoryCacheStore{}
	r, _ := NewRuntime(Dependencies{Store: store})
	ctx, config, raw := cacheTestRequest(t)
	creates := 0
	ops := cacheTestOperations(t, &creates)
	if _, _, err := r.Prepare(ctx, config, raw, false, ops); err != nil {
		t.Fatal(err)
	}
	calls := 0
	last := errors.New("second request failed")
	ops.Execute = func(_ context.Context, request json.RawMessage) ([]byte, error) {
		calls++
		if calls == 1 {
			return nil, generation.HTTPError{StatusCode: 404, Body: `{"error":{"code":404,"status":"NOT_FOUND","message":"cachedContents/cache-1 missing"}}`}
		}
		if cachedName(request) != "cachedContents/cache-2" {
			t.Errorf("rebuilt resource: %s", cachedName(request))
		}
		return nil, last
	}
	if _, err := r.Execute(ctx, config, raw, ops); err != last {
		t.Fatalf("lost retry error: %v", err)
	}
	if calls != 2 || creates != 2 || store.deletes != 1 {
		t.Fatalf("calls=%d creates=%d deletes=%d", calls, creates, store.deletes)
	}
}

type countingCoordinator struct{ releaseCalls int }

func (c *countingCoordinator) AcquireWithWait(context.Context, string, int, time.Duration) (func(), error) {
	return func() { c.releaseCalls++ }, nil
}
func TestLockTimeoutAndReleaseAreBoundedAndIdempotent(t *testing.T) {
	coord := &countingCoordinator{}
	r, _ := NewRuntime(Dependencies{Store: &memoryCacheStore{}, Coordinator: coord})
	release, ok := r.acquire(context.Background(), "same")
	if !ok {
		t.Fatal("first lock refused")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := r.acquire(ctx, "same"); ok {
		t.Fatal("contended canceled lock acquired")
	}
	release()
	release()
	if coord.releaseCalls != 1 || len(r.locks) != 0 {
		t.Fatalf("release=%d locks=%d", coord.releaseCalls, len(r.locks))
	}
}

func TestCachedContent404RequiresExactResourceAndStatus(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"error":{"code":404,"status":"NOT_FOUND","message":"cachedContents/cache-1 missing"}}`, true},
		{`{"error":{"code":404,"status":"NOT_FOUND","message":"model missing"}}`, false},
		{`{"error":{"code":400,"message":"cachedContents/cache-1 missing"}}`, false},
		{`{"error":{"code":404,"status":"PERMISSION_DENIED","message":"cachedContents/cache-1 denied"}}`, false},
	} {
		if got := isGeminiCachedContentNotFound(generation.HTTPError{StatusCode: 404, Body: tc.body}, "cachedContents/cache-1"); got != tc.want {
			t.Errorf("classification=%v want=%v body=%s", got, tc.want, tc.body)
		}
	}
}
