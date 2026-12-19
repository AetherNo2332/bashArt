import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createChannelAdminAdapter } from './adapter'
import type { AdminChannelDTO } from './contracts'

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

describe('capabilities/channeladmin adapter', () => {
  test('listChannels 读取渠道行并保留 wire 字段', async () => {
    const channel: AdminChannelDTO = {
      id: 'c1',
      scope: 'system',
      enabled: true,
      name: 'Primary',
      sort_order: 0,
      base_url: 'https://api.example.com',
      api_format: 'acme',
      concurrency_limit: 4,
      created_at: '2026-12-14T12:00:00Z',
      updated_at: '2026-12-14T12:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, [channel]))
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const got = await adapter.listChannels()
    expect(got).toEqual([channel])
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/channels?include_disabled=true')
  })

  test('listChannelModels 与 listChannelHealth 走各自只读端点', async () => {
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input.includes('/snapshot')) return jsonResponse(200, [])
      return jsonResponse(200, [])
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    await adapter.listChannelModels()
    await adapter.listChannelHealth()

    expect(calls.map((call) => call.input)).toEqual([
      '/admin/channel-models/snapshot?include_disabled=true',
      '/admin/channel-health',
    ])
  })
})
