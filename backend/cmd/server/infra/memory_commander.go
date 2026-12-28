package infra

// MemoryCommander is an in-process, single-instance development implementation
// of Commander. All state lives in a mutex-guarded map inside this value, so it
// deliberately provides NO cross-instance sharing semantics: two processes (or
// two distinct MemoryCommander values) never observe each other's keys,
// counters, leases or publishes. Use RedisClient for production or any
// deployment that needs atomicity across instances.
//
// The method semantics mirror the Lua scripts in redis.go and the go-redis
// adapter in redis_client.go, including first-write-only TTLs and expired-key
// lazy eviction.

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// memoryEntry is one stored key. A zero expiresAt means the key never expires.
type memoryEntry struct {
	value     string
	expiresAt time.Time
}

// MemoryCommander is the no-Redis Commander for local development.
type MemoryCommander struct {
	mu    sync.Mutex
	items map[string]memoryEntry
}

var _ Commander = (*MemoryCommander)(nil)

// NewMemoryCommander builds an empty in-memory Commander.
func NewMemoryCommander() *MemoryCommander {
	return &MemoryCommander{items: make(map[string]memoryEntry)}
}

// Close is a no-op; there is no connection or background worker to release.
func (m *MemoryCommander) Close() error { return nil }

// lookupLocked returns a live entry, evicting it first when the TTL has elapsed
// (now >= expiresAt). The caller must hold m.mu.
func (m *MemoryCommander) lookupLocked(key string, now time.Time) (memoryEntry, bool) {
	e, ok := m.items[key]
	if !ok {
		return memoryEntry{}, false
	}
	if !e.expiresAt.IsZero() && !now.Before(e.expiresAt) {
		delete(m.items, key)
		return memoryEntry{}, false
	}
	return e, true
}

// newMemoryEntry builds an entry. ttl <= 0 means no expiration.
func newMemoryEntry(value string, ttl time.Duration, now time.Time) memoryEntry {
	e := memoryEntry{value: value}
	if ttl > 0 {
		e.expiresAt = now.Add(ttl)
	}
	return e
}

// parseCounter mirrors Redis INCR/INCRBY rejecting a non-integer stored value.
func parseCounter(key, value string) (int64, error) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: counter %q: %v", ErrRedisClient, key, err)
	}
	return n, nil
}

// IncrWithTTL increments a counter, setting the TTL only on the first write.
func (m *MemoryCommander) IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	e, ok := m.lookupLocked(key, now)
	if !ok {
		m.items[key] = newMemoryEntry("1", ttl, now)
		return 1, nil
	}
	n, err := parseCounter(key, e.value)
	if err != nil {
		return 0, err
	}
	n++
	e.value = strconv.FormatInt(n, 10)
	m.items[key] = e // retain expiresAt: traffic never extends the window
	return n, nil
}

// IncrByWithTTL adds delta, setting the TTL only when the key is new or expired.
func (m *MemoryCommander) IncrByWithTTL(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	e, ok := m.lookupLocked(key, now)
	if !ok {
		m.items[key] = newMemoryEntry(strconv.FormatInt(delta, 10), ttl, now)
		return delta, nil
	}
	n, err := parseCounter(key, e.value)
	if err != nil {
		return 0, err
	}
	n += delta
	e.value = strconv.FormatInt(n, 10)
	m.items[key] = e // retain expiresAt: existing key is not renewed
	return n, nil
}

// SetNXWithTTL writes value only when the key is absent or expired.
func (m *MemoryCommander) SetNXWithTTL(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if _, ok := m.lookupLocked(key, now); ok {
		return false, nil
	}
	m.items[key] = newMemoryEntry(value, ttl, now)
	return true, nil
}

// CompareAndDelete removes the key only when its current value equals value.
// It intentionally ignores ctx: Redis.TryAcquire releases leases with a
// cancelled caller context, and a cancelled release must not leave a stale key.
func (m *MemoryCommander) CompareAndDelete(_ context.Context, key, value string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.lookupLocked(key, time.Now())
	if !ok || e.value != value {
		return false, nil
	}
	delete(m.items, key)
	return true, nil
}

// Get reads a live value; missing or expired keys report ok == false.
func (m *MemoryCommander) Get(ctx context.Context, key string) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.lookupLocked(key, time.Now())
	if !ok {
		return "", false, nil
	}
	return e.value, true, nil
}

// Set writes value with an optional TTL (ttl <= 0 means never expire).
func (m *MemoryCommander) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[key] = newMemoryEntry(value, ttl, time.Now())
	return nil
}

// Delete removes every live key and reports the number actually removed.
func (m *MemoryCommander) Delete(ctx context.Context, keys ...string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	var n int64
	for _, key := range keys {
		if _, ok := m.lookupLocked(key, now); ok {
			delete(m.items, key)
			n++
		}
	}
	return n, nil
}

// Publish is a best-effort no-op: there are no cross-process subscribers in
// this mode. It reports 0 receivers, matching the Commander contract.
func (m *MemoryCommander) Publish(ctx context.Context, _ string, _ string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return 0, nil
}
