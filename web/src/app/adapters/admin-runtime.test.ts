import { afterEach, describe, expect, test } from 'bun:test'

const realFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = realFetch
})

describe('admin-runtime 协议目录接线', () => {
  test('协议目录经 /api 基址请求 /api/admin/protocols，避免命中 SPA fallback', async () => {
    const calls: string[] = []
    globalThis.fetch = (async (input: RequestInfo | URL) => {
      calls.push(String(input))
      return new Response('[]', {
        status: 200,
        headers: { 'content-type': 'application/json' },
      })
    }) as typeof fetch

    const { appAdminProtocolAdapter } = await import('./admin-runtime')
    const rows = await appAdminProtocolAdapter.listProtocols()

    expect(rows).toEqual([])
    expect(calls).toEqual(['/api/admin/protocols'])
  })
})
