package infra

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoadConfig_DefaultsAndOverrides(t *testing.T) {
	cfg, err := LoadConfig(func(key string) string {
		switch key {
		case "BASHART_DB_DSN":
			return "postgres://localhost/bashart"
		case "BASHART_REDIS_ADDR":
			return "127.0.0.1:6379"
		case "BASHART_SHUTDOWN_TIMEOUT":
			return "5s"
		case "BASHART_DB_MAX_OPEN":
			return "7"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.HTTPAddr != ":8080" || cfg.Timezone != DefaultTimezone {
		t.Fatalf("defaults = %+v", cfg)
	}
	if cfg.ShutdownTimeout != 5*time.Second || cfg.Database.MaxOpenConns != 7 {
		t.Fatalf("overrides = %+v", cfg)
	}
	if cfg.Redis.KeyPrefix != "bashart:" {
		t.Fatalf("prefix = %q", cfg.Redis.KeyPrefix)
	}
}

func TestLoadConfig_RejectsBadValues(t *testing.T) {
	cases := map[string]struct{ key, value string }{
		"bad timeout":  {"BASHART_SHUTDOWN_TIMEOUT", "soon"},
		"bad redis db": {"BASHART_REDIS_DB", "x"},
		"bad pool":     {"BASHART_DB_MAX_OPEN", "0"},
		"bad timezone": {"BASHART_TIMEZONE", "Mars/Olympus"},
	}
	for name, tc := range cases {
		_, err := LoadConfig(func(key string) string {
			if key == tc.key {
				return tc.value
			}
			return ""
		})
		if !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := LoadConfig(nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("nil lookup: %v", err)
	}
}

func TestOpenDatabase_RequiresRegisteredDriver(t *testing.T) {
	// The binary links no SQL driver by design (deployment supplies one), so the
	// factory must fail closed with an actionable message instead of panicking.
	_ = RegisteredDrivers()
	if _, err := OpenDatabase(DatabaseConfig{}); !errors.Is(err, ErrMissingDriver) {
		t.Fatalf("empty driver: %v", err)
	}
	_, err := OpenDatabase(DatabaseConfig{Driver: "definitely-not-linked", DSN: "x", MaxOpenConns: 1})
	if !errors.Is(err, ErrMissingDriver) {
		t.Fatalf("unknown driver: %v", err)
	}
	if !strings.Contains(err.Error(), "registered") {
		t.Fatalf("error must list registered drivers: %v", err)
	}
	if err := CloseDatabase(nil); err != nil {
		t.Fatalf("close nil: %v", err)
	}
}

// fakeCommander is an in-memory Commander with the same atomicity contract.
type fakeCommander struct {
	mu     sync.Mutex
	values map[string]string
	ttl    map[string]time.Duration
}

func newFakeCommander() *fakeCommander {
	return &fakeCommander{values: map[string]string{}, ttl: map[string]time.Duration{}}
}

func (f *fakeCommander) IncrWithTTL(_ context.Context, key string, ttl time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := int64(0)
	if v, ok := f.values[key]; ok {
		for _, r := range v {
			n = n*10 + int64(r-'0')
		}
	}
	n++
	f.values[key] = itoa(n)
	if _, ok := f.ttl[key]; !ok {
		f.ttl[key] = ttl
	}
	return n, nil
}

func (f *fakeCommander) IncrByWithTTL(_ context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, _ := strconv.ParseInt(f.values[key], 10, 64)
	current += delta
	f.values[key] = strconv.FormatInt(current, 10)
	if _, ok := f.ttl[key]; !ok {
		f.ttl[key] = ttl
	}
	return current, nil
}

func (f *fakeCommander) SetNXWithTTL(_ context.Context, key, value string, ttl time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.values[key]; ok {
		return false, nil
	}
	f.values[key] = value
	f.ttl[key] = ttl
	return true, nil
}

func (f *fakeCommander) CompareAndDelete(_ context.Context, key, value string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.values[key] != value {
		return false, nil
	}
	delete(f.values, key)
	delete(f.ttl, key)
	return true, nil
}

func (f *fakeCommander) Get(_ context.Context, key string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.values[key]
	return v, ok, nil
}

func (f *fakeCommander) Set(_ context.Context, key, value string, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.values[key] = value
	if ttl > 0 {
		f.ttl[key] = ttl
	}
	return nil
}

func (f *fakeCommander) Delete(_ context.Context, keys ...string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	for _, k := range keys {
		if _, ok := f.values[k]; ok {
			delete(f.values, k)
			delete(f.ttl, k)
			n++
		}
	}
	return n, nil
}

func (f *fakeCommander) Publish(_ context.Context, _ string, _ string) (int64, error) {
	return 1, nil
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func newRedis(t *testing.T) (*Redis, *fakeCommander) {
	t.Helper()
	fake := newFakeCommander()
	r, err := NewRedis(RedisConfig{KeyPrefix: "bashart:"}, fake)
	if err != nil {
		t.Fatalf("new redis: %v", err)
	}
	return r, fake
}

func TestNewRedis_RequiresCommander(t *testing.T) {
	if _, err := NewRedis(RedisConfig{}, nil); !errors.Is(err, ErrInvalidRedis) {
		t.Fatalf("err = %v", err)
	}
}

func TestRedis_CounterIsAtomicUnderConcurrency(t *testing.T) {
	r, fake := newRedis(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	const n = 64
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			if _, err := r.Counter(ctx, "auth-hour:u1", time.Hour); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := fake.values[r.Key("auth-hour:u1")]; got != "64" {
		t.Fatalf("counter = %q", got)
	}
	if fake.ttl[r.Key("auth-hour:u1")] != time.Hour {
		t.Fatalf("ttl = %v", fake.ttl[r.Key("auth-hour:u1")])
	}
	if _, err := r.Counter(ctx, "k", 0); err == nil {
		t.Fatal("zero ttl accepted")
	}
}

func TestRedis_LeaseSemantics(t *testing.T) {
	r, fake := newRedis(t)
	ctx := context.Background()
	release, ok, err := r.TryAcquire(ctx, "lock:startup-backfill", time.Minute)
	if err != nil || !ok {
		t.Fatalf("acquire = %v, %v", ok, err)
	}
	if _, ok, _ := r.TryAcquire(ctx, "lock:startup-backfill", time.Minute); ok {
		t.Fatal("second holder acquired the same lease")
	}
	if err := release(); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := release(); err != nil {
		t.Fatalf("release must be idempotent: %v", err)
	}
	if _, ok, _ := r.TryAcquire(ctx, "lock:startup-backfill", time.Minute); !ok {
		t.Fatal("lease not reusable after release")
	}

	// A stale holder must not delete the lease of the current holder.
	current := fake.values[r.Key("lock:startup-backfill")]
	if _, err := fake.CompareAndDelete(ctx, r.Key("lock:startup-backfill"), "stale-token"); err != nil {
		t.Fatal(err)
	}
	if fake.values[r.Key("lock:startup-backfill")] != current {
		t.Fatal("stale token deleted another holder's lease")
	}
}

func TestRedis_KeyValueAndPublish(t *testing.T) {
	r, _ := newRedis(t)
	ctx := context.Background()
	if err := r.Put(ctx, "policysettings:ver", "7", 0); err != nil {
		t.Fatalf("put: %v", err)
	}
	value, ok, err := r.Get(ctx, "policysettings:ver")
	if err != nil || !ok || value != "7" {
		t.Fatalf("get = %q, %v, %v", value, ok, err)
	}
	if err := r.Delete(ctx, "policysettings:ver"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok, _ := r.Get(ctx, "policysettings:ver"); ok {
		t.Fatal("key survived delete")
	}
	if err := r.Publish(ctx, "bashart:policysettings:ver", "8"); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := r.Publish(ctx, "  ", "8"); err == nil {
		t.Fatal("blank channel accepted")
	}
	if err := r.Delete(ctx); err != nil {
		t.Fatalf("empty delete: %v", err)
	}
}

// contextCheckingCommander refuses a CompareAndDelete on a cancelled context,
// the same way the real RESP client stops an in-flight command.
type contextCheckingCommander struct{ *fakeCommander }

func (c *contextCheckingCommander) CompareAndDelete(ctx context.Context, key, value string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return c.fakeCommander.CompareAndDelete(ctx, key, value)
}

// TestRedis_LeaseReleaseSurvivesCallerContextCancellation pins the shutdown
// path: maintenance cancels its run context before calling release, so release
// must detach from that cancellation instead of leaving the key until its TTL.
func TestRedis_LeaseReleaseSurvivesCallerContextCancellation(t *testing.T) {
	fake := newFakeCommander()
	r, err := NewRedis(RedisConfig{KeyPrefix: "bashart:"}, &contextCheckingCommander{fakeCommander: fake})
	if err != nil {
		t.Fatalf("new redis: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	release, ok, err := r.TryAcquire(ctx, "lock:shutdown", time.Minute)
	if err != nil || !ok {
		t.Fatalf("acquire = (%v, %v), want held", ok, err)
	}
	cancel()
	if err := release(); err != nil {
		t.Fatalf("release after the caller context was cancelled: %v", err)
	}
	if _, ok, _ := r.TryAcquire(context.Background(), "lock:shutdown", time.Minute); !ok {
		t.Fatal("lease was not released after the caller context was cancelled")
	}
}
