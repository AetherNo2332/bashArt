import { describe, expect, test } from 'bun:test'
import type { PerformanceSnapshotDTO } from '@/capabilities/observability'
import { databaseConnected, viewObservabilityStatus, viewRedis } from './observability-view'

function snapshot(status: 'healthy' | 'degraded'): PerformanceSnapshotDTO {
  return {
    collected_at: '2026-12-24T00:00:00Z',
    process: {
      uptime_seconds: 10,
      go_version: 'go1.22',
      os: 'linux',
      arch: 'amd64',
      num_cpu: 4,
      gomaxprocs: 4,
      goroutines: 10,
      heap_alloc_bytes: 1,
      heap_sys_bytes: 2,
      heap_objects: 3,
      sys_bytes: 4,
      gc_count: 1,
    },
    build: { version: '1', revision: 'r', build_time: '', database_driver: 'sqlite' },
    status,
    database: {
      connected: true,
      ping_latency_ms: 1,
      max_open_connections: 10,
      open_connections: 2,
      in_use: 1,
      idle: 1,
      wait_count: 0,
      wait_duration_ms: 0,
      max_idle_closed: 0,
      max_lifetime_closed: 0,
      database_bytes: 1048576,
    },
    redis: {
      configured: true,
      connected: true,
      keys: 42,
      latency_ms: 1,
      version: '7.4.0',
      uptime_seconds: 10,
      used_memory_bytes: 1024,
      peak_memory_bytes: 2048,
      max_memory_bytes: 0,
      max_memory_policy: 'noeviction',
      connected_clients: 2,
      blocked_clients: 0,
      ops_per_second: 5,
      keyspace_hits: 9,
      keyspace_misses: 1,
      hit_rate_percent: 90,
      expired_keys: 0,
      evicted_keys: 0,
      pool: {
        total_conns: 0,
        idle_conns: 0,
        pending_requests: 0,
        hits: 0,
        misses: 0,
        timeouts: 0,
      },
    },
    schema: { current: '00002', expected: '00002', ready: true, pending: [] },
  }
}

describe('observability 状态视图', () => {
  test('healthy / degraded / null 映射徽标语气', () => {
    expect(viewObservabilityStatus(snapshot('healthy'))).toMatchObject({ status: 'healthy', healthy: true, tone: 'success' })
    expect(viewObservabilityStatus(snapshot('degraded'))).toMatchObject({ status: 'degraded', healthy: false, tone: 'warning' })
    expect(viewObservabilityStatus(null)).toMatchObject({ status: 'unknown', healthy: false, tone: 'neutral' })
  })

  test('数据库连接事实透传', () => {
    expect(databaseConnected(snapshot('healthy').database)).toBe(true)
    expect(databaseConnected(undefined)).toBe(false)
  })

  test('Redis 运行时视图取装配 / 连通 / 键数，缺省归零', () => {
    const view = viewRedis(snapshot('healthy').redis)
    expect(view).toMatchObject({ configured: true, connected: true, keys: 42 })
    expect(viewRedis(undefined)).toMatchObject({ configured: false, connected: false, keys: 0 })
  })
})
