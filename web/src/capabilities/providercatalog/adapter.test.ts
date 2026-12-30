import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createProviderCatalogAdapter } from './adapter'
import {
  classifyProviderCatalogError,
  ProviderCatalogError,
  type ProviderCatalogErrorCode,
  type ProviderCatalogViewDTO,
} from './contracts'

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

const VIEW: ProviderCatalogViewDTO = {
  source: 'live',
  notice: '',
  updated_at: '2026-12-24T00:00:00Z',
  fetched_at: '2026-12-24T00:00:00Z',
  tags: [{ id: 'hot', label: 'Hot', tone: 'success' }],
  providers: [
    {
      id: 'p/1',
      name: 'Alpha',
      tags: ['hot'],
      logo: '',
      summary: 'demo',
      website: 'https://alpha.example',
      starts_at: '2026-12-01T00:00:00Z',
      ends_at: '2027-01-01T00:00:00Z',
      permanent: false,
      base_url: 'https://api.alpha.example/v1',
      key_guide: { url: '', steps: ['step 1'], key_pattern: '^sk-', promo: '' },
      models: [
        {
          model_key: 'alpha-1',
          provider_model_key: 'alpha-v1',
          display_name: 'Alpha 1',
          capability: 'text',
          protocol: 'openai',
          description: '',
          icon: '',
          supported: true,
          unsupported_reason: '',
          price_tiers: [
            {
              selector: { resolution: '1024x1024', attributes: { quality: 'hd' } },
              billing_mode: 'token',
              cost_unit_microcredits: 0,
              cost_input_microcredits: 1000,
              cost_output_microcredits: 2000,
              cost_cached_microcredits: 0,
              cost_cache_write_microcredits: 0,
            },
          ],
        },
      ],
      installed_count: 2,
    },
  ],
}

describe('capabilities/providercatalog adapter', () => {
  test('getCatalog / refreshCatalog 分别走 GET 与 POST，解包信封并保留来源', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { data: VIEW }))
    const adapter = createProviderCatalogAdapter({ fetchImpl })

    const read = await adapter.getCatalog()
    const refreshed = await adapter.refreshCatalog()
    expect(read).toEqual(VIEW)
    expect(refreshed).toEqual(VIEW)
    expect(calls.map((call) => [call.input, call.init.method])).toEqual([
      ['/admin/provider-catalog', 'GET'],
      ['/admin/provider-catalog/refresh', 'POST'],
    ])
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('verifyKey 走 encodeURIComponent 路径并发送 api_key；install 透传完整载荷', async () => {
    const verified = { upstream_model_count: 3, available_models: ['alpha-1'], missing_models: ['alpha-2'] }
    const receipt = { channel_id: 'ch-1', channel_name: 'Alpha', installed_model_count: 1 }
    const { fetchImpl, calls } = fakeFetch((input) =>
      jsonResponse(200, input.endsWith('/verify') ? verified : receipt),
    )
    const adapter = createProviderCatalogAdapter({ baseUrl: '', fetchImpl })
    const signal = new AbortController().signal

    const gotVerify = await adapter.verifyKey('p/1', ' sk-test ', signal)
    const gotInstall = await adapter.install(
      'p/1',
      {
        name: 'Alpha',
        api_key: 'sk-test',
        markup_percent: 30,
        models: [{ model_key: 'alpha-1', markup_percent: null }],
        enabled: true,
      },
      signal,
    )
    expect(gotVerify).toEqual(verified)
    expect(gotInstall).toEqual(receipt)
    expect(calls[0]?.input).toBe('/admin/provider-catalog/p%2F1/verify')
    expect(calls[0]?.init.signal).toBe(signal)
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({ api_key: ' sk-test ' })
    expect(calls[1]?.input).toBe('/admin/provider-catalog/p%2F1/install')
    expect(JSON.parse(String(calls[1]?.init.body))).toEqual({
      name: 'Alpha',
      api_key: 'sk-test',
      markup_percent: 30,
      models: [{ model_key: 'alpha-1', markup_percent: null }],
      enabled: true,
    })
  })

  test('403 / 400 / 404 / 409 / 502|503 与 wire code 分类为 ProviderCatalogError', async () => {
    const cases: Array<[number, string, ProviderCatalogErrorCode]> = [
      [403, '', 'forbidden'],
      [400, 'providercatalog.invalid_input', 'invalid_input'],
      [404, 'providercatalog.not_found', 'not_found'],
      [409, 'providercatalog.conflict', 'conflict'],
      [502, 'providercatalog.unavailable', 'unavailable'],
      [503, '', 'unavailable'],
      [502, 'providercatalog.invalid_credentials', 'invalid_credentials'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'failed' }))
      await expect(createProviderCatalogAdapter({ fetchImpl }).verifyKey('p1', 'bad')).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<ProviderCatalogError>)
    }
  })

  test('abort 与网络异常分别分类为 aborted / network，不吞成空结果', async () => {
    const aborted = (async () => {
      const error = new Error('aborted')
      error.name = 'AbortError'
      throw error
    }) as unknown as FetchLike
    await expect(createProviderCatalogAdapter({ fetchImpl: aborted }).getCatalog()).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
    })
    const offline = (async () => {
      throw new Error('offline')
    }) as unknown as FetchLike
    await expect(createProviderCatalogAdapter({ fetchImpl: offline }).getCatalog()).rejects.toMatchObject({
      kind: 'network',
      status: 0,
    })
  })

  test('classifyProviderCatalogError 对未知 code / status 归 unknown，保留原始 code', () => {
    const err = classifyProviderCatalogError(500, 'upstream.boom', 'boom')
    expect(err.kind).toBe('unknown')
    expect(err.code).toBe('upstream.boom')
    expect(err.status).toBe(500)
  })
})
