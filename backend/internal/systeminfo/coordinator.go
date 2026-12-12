package systeminfo

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/observability"
)

// CoordinatorSource is the runtime coordination owner exposed to the admin
// snapshot; the adapter never creates or caches a coordinator of its own.
type CoordinatorSource interface {
	HasRedis() bool
	Redis() *redis.Client
	LocalRateCount() int
	ClearLocalRate() int
}

// CoordinatorAdapter projects the platform coordinator into the read and clear
// ports used by the admin service.
type CoordinatorAdapter struct{ source CoordinatorSource }

var _ CoordinatorPort = (*CoordinatorAdapter)(nil)

func NewCoordinatorAdapter(source CoordinatorSource) (*CoordinatorAdapter, error) {
	if nilAdminPort(source) {
		return nil, kernel.NewAppError(503, "系统性能服务未配置")
	}
	return &CoordinatorAdapter{source: source}, nil
}

func (a *CoordinatorAdapter) Snapshot(ctx context.Context) SystemPerformanceRedis {
	result := SystemPerformanceRedis{Mode: "local", StatusMessage: "未配置 Redis，当前使用单实例本地协调", CacheGroups: make([]SystemPerformanceCacheGroup, 0, len(CacheDefinitions()))}
	if nilAdminPort(a.source) || !a.source.HasRedis() {
		var keys int64
		if !nilAdminPort(a.source) {
			keys = int64(a.source.LocalRateCount())
		}
		result.CacheGroups = append(result.CacheGroups, SystemPerformanceCacheGroup{ID: "rateLimits", Label: "本地请求频控", Keys: keys, Clearable: true})
		return result
	}
	result.Configured, result.Mode = true, "redis"
	started := time.Now()
	client := a.source.Redis()
	if client == nil || client.Ping(ctx).Err() != nil {
		result.StatusMessage = "Redis 暂时不可用"
		return result
	}
	result.Connected = true
	result.LatencyMs = max(1, time.Since(started).Milliseconds())
	result.StatusMessage = "Redis 连接正常"
	if size, err := client.DBSize(ctx).Result(); err == nil {
		result.Keys = size
	}
	if info, err := client.Info(ctx, "server", "clients", "memory", "stats").Result(); err == nil {
		populateRedisInfo(&result, info)
	}
	pool := client.PoolStats()
	result.Pool = SystemPerformanceRedisPool{Hits: pool.Hits, Misses: pool.Misses, Timeouts: pool.Timeouts, TotalConnections: pool.TotalConns, IdleConnections: pool.IdleConns, StaleConnections: pool.StaleConns, PendingRequests: pool.PendingRequests}
	for _, definition := range CacheDefinitions() {
		count, _ := scanRedis(ctx, client, definition.Pattern, false)
		result.CacheGroups = append(result.CacheGroups, SystemPerformanceCacheGroup{ID: definition.ID, Label: definition.Label, Keys: count, Clearable: true})
	}
	return result
}

func (a *CoordinatorAdapter) ClearRuntime(ctx context.Context) ([]AdminCacheClearGroupResult, error) {
	out := []AdminCacheClearGroupResult{}
	if nilAdminPort(a.source) {
		return out, nil
	}
	if !a.source.HasRedis() {
		return append(out, AdminCacheClearGroupResult{ID: "rateLimits", DeletedKeys: int64(a.source.ClearLocalRate())}), nil
	}
	if a.source.Redis() == nil {
		return nil, errors.New("清理 Redis 运行时缓存失败")
	}
	for _, definition := range CacheDefinitions() {
		count, err := scanRedis(ctx, a.source.Redis(), definition.Pattern, true)
		if err != nil {
			return nil, errors.New("清理 Redis 运行时缓存失败")
		}
		out = append(out, AdminCacheClearGroupResult{ID: definition.ID, DeletedKeys: count})
	}
	return out, nil
}

func populateRedisInfo(result *SystemPerformanceRedis, info string) {
	values := observability.ParseRedisInfo(info)
	result.Version = values["redis_version"]
	result.UptimeSeconds = observability.RedisInfoInt(values, "uptime_in_seconds")
	result.UsedMemoryBytes = observability.RedisInfoInt(values, "used_memory")
	result.PeakMemoryBytes = observability.RedisInfoInt(values, "used_memory_peak")
	result.MaxMemoryBytes = observability.RedisInfoInt(values, "maxmemory")
	result.MaxMemoryPolicy = values["maxmemory_policy"]
	result.Clients = observability.RedisInfoInt(values, "connected_clients")
	result.BlockedClients = observability.RedisInfoInt(values, "blocked_clients")
	result.OpsPerSecond = observability.RedisInfoInt(values, "instantaneous_ops_per_sec")
	result.ExpiredKeys = observability.RedisInfoInt(values, "expired_keys")
	result.EvictedKeys = observability.RedisInfoInt(values, "evicted_keys")
	result.HitRate = observability.RedisCacheHitRate(observability.RedisInfoInt(values, "keyspace_hits"), observability.RedisInfoInt(values, "keyspace_misses"))
}

func scanRedis(ctx context.Context, client *redis.Client, pattern string, remove bool) (int64, error) {
	var cursor uint64
	var count int64
	for {
		keys, next, err := client.Scan(ctx, cursor, pattern, 200).Result()
		if err != nil {
			return count, err
		}
		if remove && len(keys) > 0 {
			deleted, err := client.Unlink(ctx, keys...).Result()
			if err != nil {
				return count, err
			}
			count += deleted
		} else if !remove {
			count += int64(len(keys))
		}
		cursor = next
		if cursor == 0 {
			return count, nil
		}
	}
}
