//go:build redis_live

package infra

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRedisClient_LiveInfo reads the four-section INFO reply of a real Redis.
// miniredis refuses a multi-section INFO (cmd_info.go accepts at most one), so
// this case needs an explicit server through BASHART_TEST_REDIS_ADDR. A missing
// address fails the case instead of silently skipping it, matching the pg_live
// convention in this repository.
func TestRedisClient_LiveInfo(t *testing.T) {
	addr := strings.TrimSpace(os.Getenv("BASHART_TEST_REDIS_ADDR"))
	if addr == "" {
		t.Fatal("BASHART_TEST_REDIS_ADDR is required: the four-section INFO needs a real Redis")
	}
	c, err := NewRedisClientFromConfig(RedisConfig{
		Addr:         addr,
		DialTimeout:  2 * time.Second,
		PoolSize:     2,
		MinIdleConns: 1,
	})
	if err != nil {
		t.Fatalf("NewRedisClientFromConfig: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	info, err := c.Info(context.Background())
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if !strings.Contains(info, "connected_clients") {
		t.Fatalf("INFO reply %q, want the clients section", info)
	}

	// The pool snapshot is driver-side fact: readable on a live client with no
	// extra command, and bounded by the real pool.
	snapshot := c.PoolStats()
	if snapshot.IdleConns > snapshot.TotalConns {
		t.Fatalf("pool snapshot = %+v, want idle <= total", snapshot)
	}
}
