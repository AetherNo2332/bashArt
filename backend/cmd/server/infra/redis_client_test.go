package infra

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

// newRedisClientAt binds one adapter to an in-process Redis. go-redis speaks the
// real protocol against miniredis, so the pool, the Lua evaluation and the error
// mapping are exercised end to end without an external server.
func newRedisClientAt(t *testing.T, srv *miniredis.Miniredis) *RedisClient {
	t.Helper()
	c, err := NewRedisClientFromConfig(RedisConfig{
		Addr:         srv.Addr(),
		DialTimeout:  2 * time.Second,
		PoolSize:     2,
		MinIdleConns: 1,
	})
	if err != nil {
		t.Fatalf("NewRedisClientFromConfig: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func newRedisClient(t *testing.T) (*RedisClient, *miniredis.Miniredis) {
	t.Helper()
	srv := miniredis.RunT(t)
	return newRedisClientAt(t, srv), srv
}

// The first increment opens the window; later increments must not extend it.
func TestRedisClient_IncrWithTTLKeepsTheFirstWindow(t *testing.T) {
	c, srv := newRedisClient(t)
	ctx := context.Background()

	n, err := c.IncrWithTTL(ctx, "rate:window", 30*time.Second)
	if err != nil || n != 1 {
		t.Fatalf("first incr = (%d, %v), want (1, nil)", n, err)
	}
	if ttl := srv.TTL("rate:window"); ttl != 30*time.Second {
		t.Fatalf("ttl after first incr = %v, want 30s", ttl)
	}

	srv.FastForward(10 * time.Second)
	n, err = c.IncrWithTTL(ctx, "rate:window", 30*time.Second)
	if err != nil || n != 2 {
		t.Fatalf("second incr = (%d, %v), want (2, nil)", n, err)
	}
	if ttl := srv.TTL("rate:window"); ttl != 20*time.Second {
		t.Fatalf("ttl after second incr = %v, want the untouched 20s", ttl)
	}
}

func TestRedisClient_IncrByWithTTLAddsDelta(t *testing.T) {
	c, srv := newRedisClient(t)
	ctx := context.Background()

	n, err := c.IncrByWithTTL(ctx, "quota:bytes", 512, time.Minute)
	if err != nil || n != 512 {
		t.Fatalf("first incrby = (%d, %v), want (512, nil)", n, err)
	}
	if ttl := srv.TTL("quota:bytes"); ttl != time.Minute {
		t.Fatalf("ttl after first incrby = %v, want 1m", ttl)
	}

	srv.FastForward(15 * time.Second)
	n, err = c.IncrByWithTTL(ctx, "quota:bytes", 128, time.Minute)
	if err != nil || n != 640 {
		t.Fatalf("second incrby = (%d, %v), want (640, nil)", n, err)
	}
	if ttl := srv.TTL("quota:bytes"); ttl != 45*time.Second {
		t.Fatalf("ttl after second incrby = %v, want the untouched 45s", ttl)
	}
}

// Two adapters over one server are two instances: only the first SET NX wins.
func TestRedisClient_SetNXWithTTLSucceedsOnce(t *testing.T) {
	c1, srv := newRedisClient(t)
	c2 := newRedisClientAt(t, srv)
	ctx := context.Background()

	ok, err := c1.SetNXWithTTL(ctx, "lease:maintenance", "token-a", time.Minute)
	if err != nil || !ok {
		t.Fatalf("first setnx = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = c2.SetNXWithTTL(ctx, "lease:maintenance", "token-b", time.Minute)
	if err != nil {
		t.Fatalf("second setnx: %v", err)
	}
	if ok {
		t.Fatal("second setnx over a live key succeeded")
	}
	if ttl := srv.TTL("lease:maintenance"); ttl != time.Minute {
		t.Fatalf("lease ttl = %v, want 1m", ttl)
	}
}

func TestRedisClient_CompareAndDeleteRequiresTheToken(t *testing.T) {
	c, srv := newRedisClient(t)
	ctx := context.Background()
	if err := c.Set(ctx, "lease:k", "token-a", time.Minute); err != nil {
		t.Fatalf("seed lease: %v", err)
	}

	ok, err := c.CompareAndDelete(ctx, "lease:k", "token-b")
	if err != nil {
		t.Fatalf("foreign token: %v", err)
	}
	if ok {
		t.Fatal("delete with a foreign token succeeded")
	}
	if !srv.Exists("lease:k") {
		t.Fatal("foreign token removed the key")
	}

	ok, err = c.CompareAndDelete(ctx, "lease:k", "token-a")
	if err != nil || !ok {
		t.Fatalf("own token = (%v, %v), want (true, nil)", ok, err)
	}
	if srv.Exists("lease:k") {
		t.Fatal("own token left the key behind")
	}
}

func TestRedisClient_GetMissingKeyIsNotAnError(t *testing.T) {
	c, srv := newRedisClient(t)
	ctx := context.Background()

	value, ok, err := c.Get(ctx, "absent")
	if err != nil || ok || value != "" {
		t.Fatalf("Get(absent) = (%q, %v, %v), want (\"\", false, nil)", value, ok, err)
	}

	if err := c.Set(ctx, "present", "value", 0); err != nil {
		t.Fatalf("set without ttl: %v", err)
	}
	if ttl := srv.TTL("present"); ttl != 0 {
		t.Fatalf("ttl of a no-expiry set = %v, want 0", ttl)
	}
	value, ok, err = c.Get(ctx, "present")
	if err != nil || !ok || value != "value" {
		t.Fatalf("Get(present) = (%q, %v, %v), want (\"value\", true, nil)", value, ok, err)
	}
}

// An empty delete must not reach the server at all.
func TestRedisClient_DeleteWithNoKeysSendsNothing(t *testing.T) {
	c, srv := newRedisClient(t)
	before := srv.CommandCount()

	n, err := c.Delete(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("empty delete = (%d, %v), want (0, nil)", n, err)
	}
	if after := srv.CommandCount(); after != before {
		t.Fatalf("command count moved %d -> %d on an empty delete", before, after)
	}
}

func TestRedisClient_DeleteReportsRemovedKeys(t *testing.T) {
	c, _ := newRedisClient(t)
	ctx := context.Background()
	for _, key := range []string{"a", "b"} {
		if err := c.Set(ctx, key, "1", 0); err != nil {
			t.Fatalf("seed %s: %v", key, err)
		}
	}

	n, err := c.Delete(ctx, "a", "b", "missing")
	if err != nil || n != 2 {
		t.Fatalf("delete = (%d, %v), want (2, nil)", n, err)
	}
}

// miniredis answers INFO with at most one section (cmd_info.go), so the
// production four-section call cannot be satisfied there. This case pins that
// the adapter really sends it and classifies the refusal instead of swallowing
// it; redis_client_live_test.go asserts the raw text against a real server.
func TestRedisClient_InfoSendsTheFourSections(t *testing.T) {
	c, _ := newRedisClient(t)

	info, err := c.Info(context.Background())
	if err == nil {
		t.Fatalf("Info on miniredis = %q, want the unsupported-section refusal", info)
	}
	if !errors.Is(err, ErrRedisClient) {
		t.Fatalf("err = %v, want ErrRedisClient", err)
	}
	if !strings.Contains(err.Error(), "info") {
		t.Fatalf("err = %v, want it to name the refused command", err)
	}
}

func TestRedisClient_DBSizeAndPing(t *testing.T) {
	c, _ := newRedisClient(t)
	ctx := context.Background()

	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	for _, key := range []string{"a", "b"} {
		if err := c.Set(ctx, key, "1", 0); err != nil {
			t.Fatalf("seed %s: %v", key, err)
		}
	}
	n, err := c.DBSize(ctx)
	if err != nil || n != 2 {
		t.Fatalf("dbsize = (%d, %v), want (2, nil)", n, err)
	}
}

func TestRedisClient_PublishWithoutSubscribers(t *testing.T) {
	c, _ := newRedisClient(t)

	n, err := c.Publish(context.Background(), "bashart:policysettings", "v2")
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if n != 0 {
		t.Fatalf("receivers = %d, want 0 with no subscriber", n)
	}
}

func TestRedisClient_CloseReportsSubsequentUse(t *testing.T) {
	c, _ := newRedisClient(t)
	if err := c.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := c.Ping(context.Background()); !errors.Is(err, ErrRedisClient) {
		t.Fatalf("ping after close = %v, want ErrRedisClient", err)
	}
}

func TestNewRedisClient_RequiresAddr(t *testing.T) {
	if _, err := NewRedisClientFromConfig(RedisConfig{}); !errors.Is(err, ErrInvalidRedis) {
		t.Fatalf("err = %v, want ErrInvalidRedis", err)
	}
}

// Pool sizing is configuration, next to the other Redis fields, so the adapter
// never invents a default.
func TestLoadConfig_RedisPoolDefaults(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Redis.PoolSize != 10 || cfg.Redis.MinIdleConns != 1 {
		t.Fatalf("pool = (%d, %d), want (10, 1)", cfg.Redis.PoolSize, cfg.Redis.MinIdleConns)
	}
}

func TestLoadConfig_RedisPoolFromEnv(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_REDIS_POOL_SIZE": "32",
		"BASHART_REDIS_MIN_IDLE":  "4",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Redis.PoolSize != 32 || cfg.Redis.MinIdleConns != 4 {
		t.Fatalf("pool = (%d, %d), want (32, 4)", cfg.Redis.PoolSize, cfg.Redis.MinIdleConns)
	}
}

func TestLoadConfig_RedisPoolRejectsOutOfRange(t *testing.T) {
	_, err := LoadConfig(lookupFrom(map[string]string{"BASHART_REDIS_POOL_SIZE": "0"}))
	if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), "BASHART_REDIS_POOL_SIZE") {
		t.Fatalf("pool size 0: err = %v, want ErrInvalidConfig naming the variable", err)
	}
	_, err = LoadConfig(lookupFrom(map[string]string{"BASHART_REDIS_MIN_IDLE": "-1"}))
	if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), "BASHART_REDIS_MIN_IDLE") {
		t.Fatalf("min idle -1: err = %v, want ErrInvalidConfig naming the variable", err)
	}
}

// A hand-built Config cannot skip the pool validation either.
func TestConfig_ValidateRejectsBadRedisPool(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	cfg.Redis.PoolSize = 0
	if err := cfg.Validate(); !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), "Redis.PoolSize") {
		t.Fatalf("pool size 0: err = %v, want ErrInvalidConfig naming Redis.PoolSize", err)
	}
	cfg.Redis.PoolSize = 10
	cfg.Redis.MinIdleConns = -1
	if err := cfg.Validate(); !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), "Redis.MinIdleConns") {
		t.Fatalf("min idle -1: err = %v, want ErrInvalidConfig naming Redis.MinIdleConns", err)
	}
}

// PoolStats reads the driver's own pool accounting: no command is sent, and the
// widened int64 fields must carry exactly the raw uint32 counters. miniredis may
// hold no live connection, so the shape asserted is 0 <= idle <= total rather
// than an exact count.
func TestRedisClient_PoolStatsMatchesTheDriver(t *testing.T) {
	c, _ := newRedisClient(t)
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}

	raw := c.client.PoolStats()
	got := c.PoolStats()
	want := RedisPoolSnapshot{
		TotalConns:      int64(raw.TotalConns),
		IdleConns:       int64(raw.IdleConns),
		PendingRequests: int64(raw.PendingRequests),
		Hits:            int64(raw.Hits),
		Misses:          int64(raw.Misses),
		Timeouts:        int64(raw.Timeouts),
	}
	if got != want {
		t.Fatalf("snapshot = %+v, want the driver's %+v", got, want)
	}
	if got.TotalConns < got.IdleConns || got.IdleConns < 0 {
		t.Fatalf("snapshot = %+v, want 0 <= idle <= total", got)
	}
}

// A client that was never built must answer with the zero snapshot: asking a
// nil adapter for pool state is a diagnostic call, never a panic.
func TestRedisClient_PoolStatsOnUnbuiltClient(t *testing.T) {
	var nilClient *RedisClient
	if got := nilClient.PoolStats(); got != (RedisPoolSnapshot{}) {
		t.Fatalf("nil receiver snapshot = %+v, want the zero value", got)
	}
	if got := (&RedisClient{}).PoolStats(); got != (RedisPoolSnapshot{}) {
		t.Fatalf("nil driver snapshot = %+v, want the zero value", got)
	}
}

// The ACL user is transport configuration like the password: unset means no
// username is sent, and surrounding blanks are trimmed instead of becoming an
// empty AUTH identity.
func TestLoadConfig_RedisUsername(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Redis.Username != "" {
		t.Fatalf("Username = %q with BASHART_REDIS_USERNAME unset, want the empty string", cfg.Redis.Username)
	}

	t.Setenv("BASHART_REDIS_USERNAME", "  bashart_acl  ")
	cfg, err = LoadConfig(func(key string) string {
		if key == "BASHART_REDIS_USERNAME" {
			return os.Getenv(key)
		}
		return ""
	})
	if err != nil {
		t.Fatalf("load with username: %v", err)
	}
	if cfg.Redis.Username != "bashart_acl" {
		t.Fatalf("Username = %q, want the trimmed %q", cfg.Redis.Username, "bashart_acl")
	}
}
