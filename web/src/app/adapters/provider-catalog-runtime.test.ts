import { afterEach, describe, expect, test } from 'bun:test'

const realFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = realFetch
})

describe('provider-catalog-runtime 服务商目录接线', () => {
  test('服务商目录经 /api 基址请求 /api/admin/provider-catalog，避免命中 SPA fallback', async () => {
    const calls: string[] = []
    globalThis.fetch = (async (input: RequestInfo | URL) => {
      calls.push(String(input))
      return new Response('{}', {
        status: 200,
        headers: { 'content-type': 'application/json' },
      })
    }) as typeof fetch

    const { appProviderCatalogAdapter } = await import('./provider-catalog-runtime')
    await appProviderCatalogAdapter.getCatalog()

    expect(calls).toEqual(['/api/admin/provider-catalog'])
  })
})
