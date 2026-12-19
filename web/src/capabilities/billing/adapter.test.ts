import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createBillingAdapter } from './adapter'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('capabilities/billing adapter', () => {
  test('解包 PascalCase 账户与账本，并透传凭证与 query', async () => {
    const calls: Array<{ url: string; init: RequestInit | undefined }> = []
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      calls.push({ url: String(input), init })
      if (String(input).endsWith('/billing/account')) {
        return jsonResponse({
          account: {
            UserID: 'u-1',
            AvailableMicrocredits: '1000000',
            ReservedMicrocredits: '250000',
            Version: 3,
          },
        })
      }
      if (String(input).includes('/billing/ledger')) {
        return jsonResponse({ entries: [], total: 0 })
      }
      return new Response('id,amount\n1,100', { status: 200, headers: { 'Content-Type': 'text/csv' } })
    }) as unknown as FetchLike

    const adapter = createBillingAdapter({ baseUrl: 'http://example.test', fetchImpl })
    const account = await adapter.getAccount()
    expect(account.UserID).toBe('u-1')
    expect(account.AvailableMicrocredits).toBe('1000000')
    expect(calls[0]?.init?.credentials).toBe('include')

    const ledger = await adapter.listLedger({ entry_type: 'charge', limit: 20, offset: 40 })
    expect(ledger.total).toBe(0)
    expect(calls[1]?.url).toBe('http://example.test/billing/ledger?entry_type=charge&limit=20&offset=40')

    const csv = await adapter.exportReconciliationCsv('2026-12-20')
    expect(csv).toContain('id,amount')
    expect(calls[2]?.url).toBe('http://example.test/billing/recon/export?day=2026-12-20')
  })

  test('错误分类映射 403 → forbidden', async () => {
    const fetchImpl = (async () =>
      jsonResponse({ code: 'billing.forbidden', message: 'denied' }, 403)) as unknown as FetchLike
    const adapter = createBillingAdapter({ fetchImpl })
    await expect(adapter.grant({ user_id: 'u-1', microcredits: 100 })).rejects.toMatchObject({
      kind: 'forbidden',
      status: 403,
      code: 'billing.forbidden',
    })
  })
})
