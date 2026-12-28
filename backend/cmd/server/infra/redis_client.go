package infra

import (
	"context"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// ErrRedisClient is the Redis client error family: dial, protocol, timeout and
// server failures of the go-redis adapter are reported under it. Every wrap uses
// %w, so the library's own sentinels (redis.Nil included) stay matchable and
// callers never compare message text.
var ErrRedisClient = errors.New("infra: redis client")

// RedisClient adapts the official go-redis client to the Commander seam. The
// library owns the connection pool, the reconnection policy and the socket
// deadlines; the Lua scripts in redis.go keep the counter and lease atomicity
// across instances.
type RedisClient struct {
	client *goredis.Client
}

// Compile-time proof that the adapter satisfies the semantic seam.
var _ Commander = (*RedisClient)(nil)

// NewRedisClientFromConfig builds the production client from validated
// configuration. go-redis applies AUTH/SELECT on every new pooled connection.
func NewRedisClientFromConfig(cfg RedisConfig) (*RedisClient, error) {
	if cfg.Addr == "" {
		return nil, fmt.Errorf("%w: Redis.Addr is required", ErrInvalidRedis)
	}
	timeout := cfg.DialTimeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	opts := &goredis.Options{
		Addr:         cfg.Addr,
		Username:     cfg.Username,
		Password:     cfg.Password,
		DB:           cfg.DB,
		DialTimeout:  timeout,
		ReadTimeout:  timeout,
		WriteTimeout: timeout,
		PoolSize:     cfg.PoolSize,
		MinIdleConns: cfg.MinIdleConns,
		// Honour context deadlines per command; the socket deadlines above stay
		// the fallback for calls that carry no deadline.
		ContextTimeoutEnabled: true,
		// No transparent retries: replaying an EVAL/INCR whose reply was lost
		// would double count a rate-limit window or revive a released lease, so
		// an ambiguous failure is returned to the caller instead of retried.
		MaxRetries: -1,
	}
	return &RedisClient{client: goredis.NewClient(opts)}, nil
}

// Close releases the pool and every idle connection.
func (c *RedisClient) Close() error { return c.client.Close() }

// RedisPoolSnapshot is the connection-pool accounting of this process, read
// from the go-redis driver. It is a live fact about the local pool, not a
// server metric: no INFO round trip is involved and the numbers describe the
// connections this instance opened.
//
// Every count is widened to int64 at this boundary so the numeric convention
// stays uniform across infra.
type RedisPoolSnapshot struct {
	TotalConns      int64
	IdleConns       int64
	PendingRequests int64
	Hits            int64
	Misses          int64
	Timeouts        int64
}

// PoolStats reports the current pool state. It sends no command and cannot
// fail; an unbuilt client (nil receiver or nil driver handle) yields the zero
// snapshot instead of panicking, so diagnostics can ask every wired client.
func (c *RedisClient) PoolStats() RedisPoolSnapshot {
	if c == nil || c.client == nil {
		return RedisPoolSnapshot{}
	}
	stats := c.client.PoolStats()
	return RedisPoolSnapshot{
		TotalConns:      int64(stats.TotalConns),
		IdleConns:       int64(stats.IdleConns),
		PendingRequests: int64(stats.PendingRequests),
		Hits:            int64(stats.Hits),
		Misses:          int64(stats.Misses),
		Timeouts:        int64(stats.Timeouts),
	}
}

// IncrWithTTL runs ScriptIncrWithTTL: the window starts on the first increment
// and traffic never extends it.
func (c *RedisClient) IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	n, err := c.client.Eval(ctx, ScriptIncrWithTTL, []string{key}, ttl.Milliseconds()).Int64()
	if err != nil {
		return 0, fmt.Errorf("%w: incr %s: %w", ErrRedisClient, key, err)
	}
	return n, nil
}

// IncrByWithTTL runs ScriptIncrByWithTTL (byte counters, quota windows).
func (c *RedisClient) IncrByWithTTL(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	n, err := c.client.Eval(ctx, ScriptIncrByWithTTL, []string{key}, delta, ttl.Milliseconds()).Int64()
	if err != nil {
		return 0, fmt.Errorf("%w: incrby %s: %w", ErrRedisClient, key, err)
	}
	return n, nil
}

// SetNXWithTTL runs ScriptSetNXWithTTL; only the first writer wins.
func (c *RedisClient) SetNXWithTTL(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	n, err := c.client.Eval(ctx, ScriptSetNXWithTTL, []string{key}, value, ttl.Milliseconds()).Int64()
	if err != nil {
		return false, fmt.Errorf("%w: setnx %s: %w", ErrRedisClient, key, err)
	}
	return n == 1, nil
}

// CompareAndDelete runs ScriptCompareAndDelete: the key is released only while
// the stored token is still ours.
func (c *RedisClient) CompareAndDelete(ctx context.Context, key, value string) (bool, error) {
	n, err := c.client.Eval(ctx, ScriptCompareAndDelete, []string{key}, value).Int64()
	if err != nil {
		return false, fmt.Errorf("%w: comparedelete %s: %w", ErrRedisClient, key, err)
	}
	return n == 1, nil
}

// Get returns ("",false,nil) for a missing key: go-redis reports that case as
// redis.Nil, which is an absence, not a failure.
func (c *RedisClient) Get(ctx context.Context, key string) (string, bool, error) {
	value, err := c.client.Get(ctx, key).Result()
	if errors.Is(err, goredis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("%w: get %s: %w", ErrRedisClient, key, err)
	}
	return value, true, nil
}

// Set writes a value with an optional TTL; a zero or negative TTL means the key
// never expires.
func (c *RedisClient) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	if ttl < 0 {
		ttl = 0
	}
	if err := c.client.Set(ctx, key, value, ttl).Err(); err != nil {
		return fmt.Errorf("%w: set %s: %w", ErrRedisClient, key, err)
	}
	return nil
}

// Delete removes keys and reports how many existed. An empty list is a no-op
// that sends no command.
func (c *RedisClient) Delete(ctx context.Context, keys ...string) (int64, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	n, err := c.client.Del(ctx, keys...).Result()
	if err != nil {
		return 0, fmt.Errorf("%w: delete: %w", ErrRedisClient, err)
	}
	return n, nil
}

// Publish sends a message on a channel and reports the receiver count.
func (c *RedisClient) Publish(ctx context.Context, channel, payload string) (int64, error) {
	n, err := c.client.Publish(ctx, channel, payload).Result()
	if err != nil {
		return 0, fmt.Errorf("%w: publish %s: %w", ErrRedisClient, channel, err)
	}
	return n, nil
}

// Ping is the liveness probe used at startup.
func (c *RedisClient) Ping(ctx context.Context) error {
	if err := c.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("%w: ping: %w", ErrRedisClient, err)
	}
	return nil
}

// Info returns the raw INFO reply of the server, clients, memory and stats
// sections. It is a read-only diagnostic command: the projection onto typed
// fields belongs to the observability capability, so this adapter runs exactly
// one command and returns its text.
func (c *RedisClient) Info(ctx context.Context) (string, error) {
	text, err := c.client.Info(ctx, "server", "clients", "memory", "stats").Result()
	if err != nil {
		return "", fmt.Errorf("%w: info: %w", ErrRedisClient, err)
	}
	return text, nil
}

// DBSize returns the number of keys in the configured logical database. It is a
// read-only diagnostic command used by the administrator runtime surface.
func (c *RedisClient) DBSize(ctx context.Context) (int64, error) {
	n, err := c.client.DBSize(ctx).Result()
	if err != nil {
		return 0, fmt.Errorf("%w: dbsize: %w", ErrRedisClient, err)
	}
	return n, nil
}
