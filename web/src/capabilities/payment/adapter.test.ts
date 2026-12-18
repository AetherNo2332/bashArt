import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createPaymentAdapter, type PaymentAdapter } from './adapter'
import type { PaymentError, PaymentErrorCode } from './contracts'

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

function csvResponse(body: string): Response {
  return new Response(body, { headers: { 'Content-Type': 'text/csv; charset=utf-8' } })
}

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): PaymentAdapter {
  return createPaymentAdapter({ baseUrl, fetchImpl })
}

describe('capabilities/payment adapter', () => {
  test('exportCsv 以 GET /billing/recon/export?day= 拉取 CSV，credentials include，回包封成 text/csv Blob', async () => {
    const { fetchImpl, calls } = fakeFetch(() => csvResponse('day,order,status\n2026-12-18,o1,paid\n'))
    const adapter = makeAdapter(fetchImpl)

    const blob = await adapter.exportCsv('2026-12-18')
    expect(blob.type).toBe('text/csv; charset=utf-8')
    expect(await blob.text()).toBe('day,order,status\n2026-12-18,o1,paid\n')

    const call = calls[0]
    expect(call?.input).toBe('/billing/recon/export?day=2026-12-18')
    expect(call?.init.method).toBe('GET')
    expect(call?.init.credentials).toBe('include')
  })

  test('AbortSignal 透传；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() => csvResponse('a,b\n'))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.exportCsv('2026-12-18', controller.signal)
    expect(calls[0]?.input).toBe('/api/billing/recon/export?day=2026-12-18')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('错误 code → 分类 kind 映射，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, PaymentErrorCode]> = [
      [400, 'payment.day', 'invalid'],
      [403, 'payment.forbidden', 'forbidden'],
      [404, 'payment.route', 'route'],
      [405, 'payment.method', 'method'],
      [409, 'payment.illegal_transition', 'conflict'],
      [429, 'payment.limit_exceeded', 'too_many_requests'],
      [503, 'payment.unavailable', 'unavailable'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.exportCsv('2026-12-18')).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<PaymentError>)
    }
  })

  test('未知错误码归 unknown，原始 code 保留', async () => {
    const { fetchImpl } = fakeFetch(() => jsonResponse(500, { code: 'payment.error', message: 'boom' }))
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.exportCsv('2026-12-18')).rejects.toMatchObject({
      kind: 'unknown',
      status: 500,
      code: 'payment.error',
    })
  })

  test('abort 与网络失败分别保留语义', async () => {
    const aborted = fakeFetch(() => {
      throw new DOMException('aborted', 'AbortError')
    })
    const abortedAdapter = makeAdapter(aborted.fetchImpl)
    await expect(abortedAdapter.exportCsv('2026-12-18')).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
      code: '',
    })

    const offline = fakeFetch(() => {
      throw new Error('network down')
    })
    const offlineAdapter = makeAdapter(offline.fetchImpl)
    await expect(offlineAdapter.exportCsv('2026-12-18')).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
    })
  })
})
