import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createLogicalModelAdapter } from './adapter'
import { createChannelAdminAdapter } from '../channeladmin/adapter'
import { createPolicySettingsAdapter } from '../policysettings/adapter'
import { createAuditAdapter } from '../audit/adapter'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('capabilities/admin-support adapters', () => {
  test('logicalmodel / channeladmin / policysettings / audit 命中精确路径与原始 JSON 体', async () => {
    const calls: Array<{ url: string; method: string; body: string | null }> = []
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      calls.push({
        url: String(input),
        method: init?.method ?? 'GET',
        body: typeof init?.body === 'string' ? init.body : null,
      })
      const url = String(input)
      if (url.endsWith('/api/models')) return jsonResponse([])
      if (url.includes('/admin/channels')) return jsonResponse([])
      if (url.includes('/admin/settings/auto_refund_enabled')) {
        return jsonResponse({ status: 'stored', key: 'auto_refund_enabled', revision: 2 })
      }
      return jsonResponse({ entries: [], total: 0 })
    }) as unknown as FetchLike

    const lm = createLogicalModelAdapter({ fetchImpl })
    const ch = createChannelAdminAdapter({ fetchImpl })
    const ps = createPolicySettingsAdapter({ fetchImpl })
    const au = createAuditAdapter({ fetchImpl })

    expect(await lm.listModels()).toEqual([])
    expect(await ch.listChannels(true)).toEqual([])
    await ps.put('auto_refund_enabled', true, 1)
    expect(await au.list({ limit: 10 })).toEqual({ entries: [], total: 0 })

    expect(calls[0]?.url).toBe('/api/models')
    expect(calls[1]?.url).toBe('/admin/channels?include_disabled=true')
    expect(calls[2]).toEqual({
      url: '/admin/settings/auto_refund_enabled?expected_revision=1',
      method: 'PUT',
      body: 'true',
    })
    expect(calls[3]?.url).toBe('/admin/audit?limit=10')
  })
})
