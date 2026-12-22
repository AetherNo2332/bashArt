import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createStorageQuotaAdapter, type StorageQuotaAdapter } from './adapter'
import type { StorageQuotaError, StorageQuotaErrorCode } from './contracts'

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

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): StorageQuotaAdapter {
  return createStorageQuotaAdapter({ baseUrl, fetchImpl })
}

const GRANT_WIRE = {
  id: 'g1',
  user_id: 'u1',
  source: 'admin',
  payment_order_id: '',
  product_id: '',
  product_name: '',
  bytes: 10_737_418_240,
  duration_days: 30,
  starts_at: '2026-12-22T00:00:00Z',
  expires_at: null,
  revoked_at: null,
  revoked_by: '',
  revoke_reason: '',
  reference_key: '',
  note: 'test grant',
  created_by: 'admin',
  created_at: '2026-12-22T00:01:00Z',
}

const STATUS_WIRE = {
  user_id: 'u1',
  used_bytes: 1024,
  reserved_bytes: 256,
  effective_bytes: 10_737_418_240,
  base_bytes: 21_474_836_480,
  daily_used_bytes: 512,
  daily_budget_bytes: 21_474_836_480,
  over_limit_since: null,
  over_limit: false,
  grace_expired: false,
  read_only: false,
}

describe('capabilities/storage-quota adapter', () => {
  test('status 读取裸体配额读模型，snake_case 字段投影为 camelCase', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, STATUS_WIRE))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.status()

    expect(got).toEqual({
      userId: 'u1',
      usedBytes: 1024,
      reservedBytes: 256,
      effectiveBytes: 10_737_418_240,
      baseBytes: 21_474_836_480,
      dailyUsedBytes: 512,
      dailyBudgetBytes: 21_474_836_480,
      overLimitSince: null,
      overLimit: false,
      graceExpired: false,
      readOnly: false,
    })
    expect(calls[0]?.input).toBe('/storage-quota/status')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('listMyGrants 解包 {grants}，逐行投影账本行', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { grants: [GRANT_WIRE] }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.listMyGrants()

    expect(got).toHaveLength(1)
    expect(got[0]).toMatchObject({
      id: 'g1',
      userId: 'u1',
      source: 'admin',
      bytes: 10_737_418_240,
      durationDays: 30,
      startsAt: '2026-12-22T00:00:00Z',
      expiresAt: null,
      revokedAt: null,
      note: 'test grant',
      createdAt: '2026-12-22T00:01:00Z',
    })
    expect(calls[0]?.input).toBe('/storage-quota/grants')
  })

  test('overview 读取裸体单用户概览，账本行逐行映射，空集合保持空数组', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        user_id: 'u1',
        used_bytes: 1024,
        reserved_bytes: 256,
        effective_bytes: 10_737_418_240,
        base_bytes: 21_474_836_480,
        grants: [GRANT_WIRE],
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.overview('u1')

    expect(got).toMatchObject({
      userId: 'u1',
      usedBytes: 1024,
      reservedBytes: 256,
      effectiveBytes: 10_737_418_240,
      baseBytes: 21_474_836_480,
    })
    expect(got.grants).toHaveLength(1)
    expect(calls[0]?.input).toBe('/storage-quota/admin/users/u1/storage')
  })

  test('issueGrant 按 wire snake_case 组装请求体，返回裸体新账本行', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(201, GRANT_WIRE))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.issueGrant('u1', {
      bytes: 10_737_418_240,
      durationDays: 30,
      note: '  test grant  ',
      referenceKey: '  admin:g1  ',
    })

    expect(got.id).toBe('g1')
    expect(calls[0]?.input).toBe('/storage-quota/admin/users/u1/storage-grants')
    expect(calls[0]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      bytes: 10_737_418_240,
      duration_days: 30,
      note: 'test grant',
      reference_key: 'admin:g1',
    })
  })

  test('revokeGrant 携带 {reason} 调撤销路由，成功不落回执', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { revoked: true }))
    const adapter = makeAdapter(fetchImpl)

    await adapter.revokeGrant('u1', 'g1', '  reclaimed  ')

    expect(calls[0]?.input).toBe('/storage-quota/admin/users/u1/storage-grants/g1/revoke')
    expect(calls[0]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({ reason: 'reclaimed' })
  })

  test('错误 code → 分类 kind 映射，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, StorageQuotaErrorCode]> = [
      [400, 'storagequota.invalid_input', 'invalid'],
      [400, 'storagequota.reason_required', 'invalid'],
      [401, 'storagequota.unauthenticated', 'unauthenticated'],
      [403, 'storagequota.forbidden', 'forbidden'],
      [404, 'storagequota.not_found', 'not_found'],
      [409, 'storagequota.grant_reference_key_taken', 'conflict'],
      [402, 'storagequota.quota_exceeded', 'over_limit'],
      [503, 'storagequota.unavailable', 'unavailable'],
      [405, 'storagequota.method', 'method'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.status()).rejects.toMatchObject({ kind, status, code })
    }
  })

  test('AbortSignal 透传；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, STATUS_WIRE))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.status(controller.signal)
    expect(calls[0]?.input).toBe('/api/storage-quota/status')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('网络失败归一为 network；中止归一为 aborted', async () => {
    const networkFetch = (async () => {
      throw new Error('network down')
    }) as unknown as FetchLike
    const adapter = makeAdapter(networkFetch)
    await expect(adapter.status()).rejects.toMatchObject({ kind: 'network' } satisfies Partial<StorageQuotaError>)

    const abortError = new Error('aborted')
    abortError.name = 'AbortError'
    const controller = new AbortController()
    controller.abort()
    const abortFetch = (async () => {
      throw abortError
    }) as unknown as FetchLike
    const abortedAdapter = makeAdapter(abortFetch)
    await expect(abortedAdapter.status(controller.signal)).rejects.toMatchObject({ kind: 'aborted' })
  })
})
