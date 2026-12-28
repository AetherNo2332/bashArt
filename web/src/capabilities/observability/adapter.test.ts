import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createObservabilityAdapter } from './adapter'
import type { ObservabilityError, ObservabilityErrorCode, ProcessSnapshotDTO } from './contracts'

interface Call {
  input: string
  init: RequestInit
}

function fakeFetch(handler: (input: string, init: RequestInit) => Response) {
  const calls: Call[] = []
  const fetchImpl = (async (input: string, init: RequestInit) => {
    calls.push({ input, init })
    return handler(input, init)
  }) as unknown as FetchLike
  return { fetchImpl, calls }
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

const PROCESS: ProcessSnapshotDTO = {
  collected_at: '2026-12-23T00:00:00Z',
  process: {
    uptime_seconds: 3600,
    go_version: 'go1.26.0',
    os: 'linux',
    arch: 'amd64',
    num_cpu: 8,
    gomaxprocs: 8,
    goroutines: 42,
    heap_alloc_bytes: 1024,
    heap_sys_bytes: 2048,
    heap_objects: 12,
    sys_bytes: 4096,
    gc_count: 3,
    last_gc_at: '2026-12-23T00:00:00Z',
  },
  build: {
    version: '1.2.3',
    revision: 'abcdef0',
    build_time: '2026-12-23T08:00:00Z',
    database_driver: 'postgres',
  },
}

describe('capabilities/observability adapter', () => {
  test('getSnapshot 读取完整快照，GET + credentials:include，wire 原样返回', async () => {
    const wire = {
      ...PROCESS,
      status: 'healthy' as const,
      database: {
        connected: true,
        ping_latency_ms: 1,
        max_open_connections: 20,
        open_connections: 3,
        in_use: 1,
        idle: 2,
        wait_count: 0,
        wait_duration_ms: 0,
        max_idle_closed: 0,
        max_lifetime_closed: 0,
        database_bytes: 2048,
      },
      redis: {
        configured: true,
        connected: true,
        keys: 42,
        latency_ms: 3,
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
          total_conns: 2,
          idle_conns: 1,
          pending_requests: 0,
          hits: 9,
          misses: 1,
          timeouts: 0,
        },
      },
      schema: { current: '00002', expected: '00002', ready: true, pending: [] },
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = createObservabilityAdapter({ baseUrl: '/api', fetchImpl })

    const got = await adapter.getSnapshot()
    expect(got).toEqual(wire)
    expect(calls[0]?.input).toBe('/api/admin/system/performance')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('getProcessSnapshot 读取进程子集（独立的 /process 端点）', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, PROCESS))
    const adapter = createObservabilityAdapter({ fetchImpl })

    const got = await adapter.getProcessSnapshot()
    expect(got).toEqual(PROCESS)
    expect(calls[0]?.input).toBe('/admin/system/performance/process')
  })

  test('503 按 wire code 分类 unavailable，保留原始 code 供页面区分哪条上游不可用', async () => {
    const cases: Array<[string, ObservabilityErrorCode]> = [
      ['observability.unavailable', 'unavailable'],
      ['observability.database.unavailable', 'unavailable'],
      ['observability.redis.unavailable', 'unavailable'],
      ['observability.forbidden', 'forbidden'],
      ['observability.method', 'method'],
      ['observability.route', 'route'],
    ]
    for (const [code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(503, { code, message: 'm' }))
      const adapter = createObservabilityAdapter({ fetchImpl })
      await expect(adapter.getSnapshot()).rejects.toMatchObject({
        kind,
        status: 503,
        code,
      } satisfies Partial<ObservabilityError>)
    }
  })

  test('403 非管理员分类 forbidden；非 JSON 成功体按 invalid_response 抛错，不当成功值', async () => {
    const { fetchImpl } = fakeFetch(
      () => new Response('<html>login</html>', { status: 200, headers: { 'Content-Type': 'text/html' } }),
    )
    const adapter = createObservabilityAdapter({ fetchImpl })
    await expect(adapter.getSnapshot()).rejects.toMatchObject({ status: 200, code: 'invalid_response' })

    const forbidden = fakeFetch(() =>
      jsonResponse(403, { code: 'observability.forbidden', message: 'administrator authorization is required' }),
    )
    const denied = createObservabilityAdapter({ fetchImpl: forbidden.fetchImpl })
    await expect(denied.getProcessSnapshot()).rejects.toMatchObject({
      kind: 'forbidden',
      status: 403,
    })
  })
})
