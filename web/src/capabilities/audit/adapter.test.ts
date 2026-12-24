import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createAuditAdapter, type AuditAdapter } from './adapter'
import type { AuditError, AuditErrorCode } from './contracts'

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

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): AuditAdapter {
  return createAuditAdapter({ baseUrl, fetchImpl })
}

describe('capabilities/audit adapter', () => {
  test('list 按筛选条件拼 query，解包 {entries, total}，metadata 投影 method/result', async () => {
    const wire = {
      entries: [
        {
          id: 'e1',
          actor_user_id: 'u1',
          action: 'identity.login_success',
          target_type: 'identity_session',
          target_id: 's1',
          summary: 'login success',
          reason: '',
          request_id: 'req-1',
          trace_id: 'trace-1',
          snapshot_username: 'alice',
          snapshot_display_name: 'Alice',
          snapshot_account: 'alice@example.com',
          metadata: { method: 'password', result: 'success', ip: '203.0.113.10', user_agent: 'agent/1', session_ref: 'sref-1' },
          created_at: '2026-12-19T01:00:00Z',
        },
      ],
      total: 1,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.list({
      action: 'identity.login_success',
      result: 'success',
      method: 'password',
      keyword: 'alice',
      ip: '203.0.113.10',
      from: '2026-12-19T00:00:00Z',
      to: '2026-12-19T23:59:59Z',
      limit: 20,
      offset: 0,
    })

    expect(got.total).toBe(1)
    expect(got.entries[0]).toEqual({
      id: 'e1',
      actorUserId: 'u1',
      action: 'identity.login_success',
      targetType: 'identity_session',
      targetId: 's1',
      summary: 'login success',
      reason: '',
      requestId: 'req-1',
      traceId: 'trace-1',
      snapshotUsername: 'alice',
      snapshotDisplayName: 'Alice',
      snapshotAccount: 'alice@example.com',
      metadata: { method: 'password', result: 'success', ip: '203.0.113.10', user_agent: 'agent/1', session_ref: 'sref-1' },
      createdAt: '2026-12-19T01:00:00Z',
      method: 'password',
      result: 'success',
      ip: '203.0.113.10',
      userAgent: 'agent/1',
      sessionRef: 'sref-1',
    })
    expect(calls[0]?.input).toBe(
      '/admin/audit?action=identity.login_success&result=success&ip=203.0.113.10&method=password&keyword=alice&from=2026-12-19T00%3A00%3A00Z&to=2026-12-19T23%3A59%3A59Z&limit=20&offset=0',
    )
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('空快照 / 空 metadata 兜底空串，缺失字段不抛错', async () => {
    const wire = {
      entries: [
        {
          id: 'e2',
          actor_user_id: 'u2',
          action: 'identity.login_failure',
          target_type: 'identity_user',
          target_id: 'u2',
          summary: 'login failed',
          reason: 'bad code',
          request_id: '',
          trace_id: '',
          created_at: '2026-12-19T02:00:00Z',
        },
      ],
      total: 1,
    }
    const { fetchImpl } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.list({ keyword: 'u2' })
    expect(got.entries[0]).toMatchObject({
      requestId: '',
      traceId: '',
      snapshotUsername: '',
      snapshotDisplayName: '',
      snapshotAccount: '',
      ip: '',
      userAgent: '',
      sessionRef: '',
      metadata: {},
    })
  })

  test('空筛选不下发 query；空 metadata 兜底空串', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { entries: [], total: 0 }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.list()
    expect(got).toEqual({ entries: [], total: 0 })
    expect(calls[0]?.input).toBe('/admin/audit')
  })

  test('错误 code → 分类 kind 映射，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, AuditErrorCode]> = [
      [400, 'audit.invalid_request', 'invalid'],
      [401, 'audit.unauthenticated', 'unauthenticated'],
      [403, 'audit.forbidden', 'forbidden'],
      [405, 'audit.method', 'method'],
      [503, 'audit.unavailable', 'unavailable'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.list()).rejects.toMatchObject({ kind, status, code })
    }
  })

  test('AbortSignal 透传；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { entries: [], total: 0 }))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.list(undefined, controller.signal)
    expect(calls[0]?.input).toBe('/api/admin/audit')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('网络失败归一为 network 分类错误', async () => {
    const fetchImpl = (async () => {
      throw new Error('network down')
    }) as unknown as FetchLike
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.list()).rejects.toMatchObject({ kind: 'network' } satisfies Partial<AuditError>)
  })
})
