import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createMailAdapter, type MailAdapter } from './adapter'
import type { MailError, MailErrorCode, SendTestEmailResultWire } from './contracts'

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

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): MailAdapter {
  return createMailAdapter({ baseUrl, fetchImpl })
}

const configWire = {
  enabled: true,
  host: 'smtp.example.com',
  port: 587,
  username: 'relay',
  encryption: 'starttls',
  from_email: 'ops@example.com',
  from_name: 'Ops',
  has_password: true,
  updated_by: 'admin',
  revision: 3,
  created_at: '2026-12-19T00:00:00Z',
  updated_at: '2026-12-19T01:00:00Z',
}

describe('capabilities/mail adapter', () => {
  test('getConfig 读取配置，snake_case wire 映射为端口类型，密码不回显', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, configWire))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.getConfig()
    expect(got).toEqual({
      enabled: true,
      host: 'smtp.example.com',
      port: 587,
      username: 'relay',
      encryption: 'starttls',
      fromEmail: 'ops@example.com',
      fromName: 'Ops',
      hasPassword: true,
      updatedBy: 'admin',
      revision: 3,
      createdAt: '2026-12-19T00:00:00Z',
      updatedAt: '2026-12-19T01:00:00Z',
    })
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.input).toBe('/admin/settings/email')
  })

  test('getConfig 404 归一为 null（未设置是数据，不是失败）', async () => {
    const missing = fakeFetch(() => jsonResponse(404, { code: 'mail.not_found', message: 'm' }))
    const missingAdapter = makeAdapter(missing.fetchImpl)
    await expect(missingAdapter.getConfig()).resolves.toBeNull()
  })

  test('saveConfig 以草稿 PATCH，响应映射为配置投影', async () => {
    const draft = {
      enabled: true,
      host: 'smtp.example.com',
      port: 587,
      username: 'relay',
      password: '',
      encryption: 'starttls',
      fromEmail: 'ops@example.com',
      fromName: 'Ops',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, configWire))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.saveConfig(draft)
    expect(got.host).toBe('smtp.example.com')
    expect(calls[0]?.init.method).toBe('PATCH')
    expect(calls[0]?.input).toBe('/admin/settings/email')
    expect(calls[0]?.init.body).toBe(
      JSON.stringify({
        enabled: draft.enabled,
        host: draft.host,
        port: draft.port,
        username: draft.username,
        password: draft.password,
        encryption: draft.encryption,
        from_email: draft.fromEmail,
        from_name: draft.fromName,
      }),
    )
  })

  test('sendTestEmail POST 收件人，回执 sent=true', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { sent: true }))
    const adapter = makeAdapter(fetchImpl)

    const got: SendTestEmailResultWire = await adapter.sendTestEmail('ops@example.com')
    const receipt: SendTestEmailResultWire = { sent: true }
    expect(got).toEqual(receipt)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.input).toBe('/admin/settings/email/test')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ recipient: 'ops@example.com' }))
  })

  test('listLogs 拼筛选与分页参数，映射日志行与 last_24h', async () => {
    const pageWire = {
      logs: [
        {
          id: 'log-1',
          user_id: 'u1',
          to_address: 'alice@example.com',
          template: 'login_code',
          purpose: 'login_code',
          subject: 'your code',
          status: 'sent',
          error: '',
          stage: '',
          reason: '',
          duration_ms: 42,
          smtp_host: 'smtp.example.com',
          created_at: '2026-12-19T02:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
      last_24h: { sent: 1 },
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, pageWire))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.listLogs({ status: 'sent', page: 1, pageSize: 20 })
    expect(got.total).toBe(1)
    expect(got.logs[0]).toEqual({
      id: 'log-1',
      userId: 'u1',
      toAddress: 'alice@example.com',
      template: 'login_code',
      purpose: 'login_code',
      subject: 'your code',
      status: 'sent',
      error: '',
      stage: '',
      reason: '',
      durationMs: 42,
      smtpHost: 'smtp.example.com',
      createdAt: '2026-12-19T02:00:00Z',
    })
    expect(got.last24h).toEqual({ sent: 1 })
    expect(calls[0]?.input).toBe('/admin/email-logs?status=sent&page=1&page_size=20')
  })

  test('listLogs 省略筛选与分页参数时不拼出 undefined / 空段，URL 无查询串，last_24h 映射为 last24h', async () => {
    const pageWire = {
      logs: [],
      total: 0,
      page: 1,
      page_size: 20,
      last_24h: { skipped: 2 },
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, pageWire))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.listLogs({})
    expect(got).toEqual({ logs: [], total: 0, page: 1, pageSize: 20, last24h: { skipped: 2 } })
    expect(calls[0]?.input).toBe('/admin/email-logs')
  })

  test('禁止 / 不可用 / 非法请求分别分类，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, MailErrorCode]> = [
      [403, 'mail.forbidden', 'forbidden'],
      [503, 'mail.unavailable', 'unavailable'],
      [429, 'mail.rate_limited', 'unavailable'],
      [400, 'mail.invalid', 'invalid'],
      [405, 'mail.method', 'method'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.getConfig()).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<MailError>)
    }
  })

  test('AbortSignal 透传；credentials include；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, configWire))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.getConfig(controller.signal)
    expect(calls[0]?.input).toBe('/api/admin/settings/email')
    expect(calls[0]?.init.signal).toBe(controller.signal)
    expect(calls[0]?.init.credentials).toBe('include')
  })
})
