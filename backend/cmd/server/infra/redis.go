package infra

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Commander is the atomic-command seam towards Redis. A go-redis client is
// adapted to it with the three documented scripts below; tests use an in-memory
// fake. Business packages never see this type: assembly passes the method set it
// needs as the capability's own narrow port.
type Commander interface {
	IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error)
	IncrByWithTTL(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error)
	SetNXWithTTL(ctx context.Context, key, value string, ttl time.Duration) (bool, error)
	CompareAndDelete(ctx context.Context, key, value string) (bool, error)
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	Delete(ctx context.Context, keys ...string) (int64, error)
	Publish(ctx context.Context, channel, payload string) (int64, error)
}

// The production adapter implements Commander by evaluating these scripts, which
// is what makes the counter and the lease atomic across instances.
const (
	// ScriptIncrWithTTL: KEYS[1]=key ARGV[1]=ttl_ms -> new value; TTL is set on
	// the first increment only, so a counter window is never extended by traffic.
	ScriptIncrWithTTL = `local v = redis.call('INCR', KEYS[1])
if v == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return v`

	// ScriptIncrByWithTTL: KEYS[1]=key ARGV[1]=delta ARGV[2]=ttl_ms -> new value.
	ScriptIncrByWithTTL = `local v = redis.call('INCRBY', KEYS[1], ARGV[1])
if redis.call('PTTL', KEYS[1]) < 0 then redis.call('PEXPIRE', KEYS[1], ARGV[2]) end
return v`

	// ScriptSetNXWithTTL: KEYS[1]=key ARGV[1]=token ARGV[2]=ttl_ms -> 1|0.
	ScriptSetNXWithTTL = `if redis.call('SET', KEYS[1], ARGV[1], 'NX', 'PX', ARGV[2]) then return 1 end
return 0`

	// ScriptCompareAndDelete: KEYS[1]=key ARGV[1]=token -> 1 when the lease was
	// ours and is now released.
	ScriptCompareAndDelete = `if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0`
)

// ErrInvalidRedis is the Redis configuration error family.
var ErrInvalidRedis = errors.New("infra: invalid redis wiring")

// Redis adapts Commander into the semantics the capabilities need: atomic
// counters, leases with a release token, shared key/value and version publish.
type Redis struct {
	cmd    Commander
	prefix string
}

// NewRedis validates the seam and freezes the key prefix.
func NewRedis(cfg RedisConfig, cmd Commander) (*Redis, error) {
	if cmd == nil {
		return nil, fmt.Errorf("%w: Commander is nil", ErrInvalidRedis)
	}
	return &Redis{cmd: cmd, prefix: cfg.KeyPrefix}, nil
}

// Key returns the fully qualified key (exported so logs can redact instead of
// guessing the prefix).
func (r *Redis) Key(key string) string { return r.prefix + key }

// Counter increments a rate-limit window and returns the new value.
func (r *Redis) Counter(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	if ttl <= 0 {
		return 0, fmt.Errorf("%w: ttl must be positive", ErrInvalidRedis)
	}
	n, err := r.cmd.IncrWithTTL(ctx, r.Key(key), ttl)
	if err != nil {
		return 0, fmt.Errorf("infra: counter %s: %w", r.Key(key), err)
	}
	return n, nil
}

// CounterBy increments a window by delta (bytes, quotas) and returns the new value.
func (r *Redis) CounterBy(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	if ttl <= 0 {
		return 0, fmt.Errorf("%w: ttl must be positive", ErrInvalidRedis)
	}
	n, err := r.cmd.IncrByWithTTL(ctx, r.Key(key), delta, ttl)
	if err != nil {
		return 0, fmt.Errorf("infra: counter %s: %w", r.Key(key), err)
	}
	return n, nil
}

// Remember records a key for ttl and reports whether this call created it.
func (r *Redis) Remember(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		return false, fmt.Errorf("%w: ttl must be positive", ErrInvalidRedis)
	}
	ok, err := r.cmd.SetNXWithTTL(ctx, r.Key(key), "1", ttl)
	if err != nil {
		return false, fmt.Errorf("infra: remember %s: %w", r.Key(key), err)
	}
	return ok, nil
}

// TryAcquire takes a distributed lease. The returned release function only
// deletes the key while the token is still ours (safe against a stale holder).
func (r *Redis) TryAcquire(ctx context.Context, key string, ttl time.Duration) (func() error, bool, error) {
	if ttl <= 0 {
		return nil, false, fmt.Errorf("%w: lease ttl must be positive", ErrInvalidRedis)
	}
	token, err := leaseToken()
	if err != nil {
		return nil, false, err
	}
	full := r.Key(key)
	ok, err := r.cmd.SetNXWithTTL(ctx, full, token, ttl)
	if err != nil {
		return nil, false, fmt.Errorf("infra: acquire %s: %w", full, err)
	}
	if !ok {
		return nil, false, nil
	}
	release := func() error {
		// Releasing must survive the caller's context being cancelled: shutdown
		// cancels the run context before maintenance gets to release its lease,
		// and a cancelled release would leave the key alive until its TTL.
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		released, err := r.cmd.CompareAndDelete(releaseCtx, full, token)
		if err != nil {
			return fmt.Errorf("infra: release %s: %w", full, err)
		}
		if !released {
			// Lease already expired or stolen: releasing again is a no-op, not an error.
			return nil
		}
		return nil
	}
	return release, true, nil
}

// Get reads a shared value.
func (r *Redis) Get(ctx context.Context, key string) (string, bool, error) {
	value, ok, err := r.cmd.Get(ctx, r.Key(key))
	if err != nil {
		return "", false, fmt.Errorf("infra: get %s: %w", r.Key(key), err)
	}
	return value, ok, nil
}

// Put writes a shared value with an optional TTL.
func (r *Redis) Put(ctx context.Context, key, value string, ttl time.Duration) error {
	if err := r.cmd.Set(ctx, r.Key(key), value, ttl); err != nil {
		return fmt.Errorf("infra: set %s: %w", r.Key(key), err)
	}
	return nil
}

// Delete removes keys (empty list is a no-op).
func (r *Redis) Delete(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	full := make([]string, len(keys))
	for i, k := range keys {
		full[i] = r.Key(k)
	}
	if _, err := r.cmd.Delete(ctx, full...); err != nil {
		return fmt.Errorf("infra: delete: %w", err)
	}
	return nil
}

// Publish sends a version notification (for example the policysettings version).
func (r *Redis) Publish(ctx context.Context, channel, payload string) error {
	if strings.TrimSpace(channel) == "" {
		return fmt.Errorf("%w: channel is empty", ErrInvalidRedis)
	}
	if _, err := r.cmd.Publish(ctx, channel, payload); err != nil {
		return fmt.Errorf("infra: publish %s: %w", channel, err)
	}
	return nil
}

func leaseToken() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("infra: lease token: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}
