import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createAgentAdapter } from './adapter'

describe('capabilities/agent adapter', () => {
  test('审批透传 Idempotency-Key 头，并流式解析 SSE 事件帧', async () => {
    let approvalHeader = ''
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      const url = String(input)
      if (url.includes('/approvals/a-1/decide')) {
        approvalHeader = new Headers(init?.headers).get('Idempotency-Key') ?? ''
        return new Response(
          JSON.stringify({
            id: 'a-1',
            run_id: 'r-1',
            tool_name: 'canvas.write',
            call_id: 'c-1',
            status: 'approved',
            requested_at: '2026-12-20T00:00:00Z',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      const sse = [
        'event: snapshot',
        'data: {"seq":0,"run_id":"r-1","kind":"snapshot","at":"2026-12-20T00:00:00Z"}',
        '',
        'id: 1',
        'event: text_delta',
        'data: {"seq":1,"run_id":"r-1","kind":"text_delta","at":"2026-12-20T00:00:01Z","text":"hi"}',
        '',
        '',
      ].join('\n')
      return new Response(sse, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
    }) as unknown as FetchLike

    const adapter = createAgentAdapter({ fetchImpl })
    const approval = await adapter.decideApproval('a-1', 'approve', 'idem-1')
    expect(approval.status).toBe('approved')
    expect(approvalHeader).toBe('idem-1')

    const controller = new AbortController()
    const events = []
    for await (const event of adapter.streamRunEvents('r-1', 0, controller.signal)) {
      events.push(event)
    }
    expect(events.length).toBe(2)
    expect(events[1]?.text).toBe('hi')
  })

  test('Sessions.List/Get/History/Rename 对齐 wire 路径、query、PATCH 与取消信号', async () => {
    const calls: Array<{ url: string; method: string; body: string | null; signal: AbortSignal | null }> = []
    const session = {
      id: 's/1',
      scope: { type: 'asset', id: 'asset-1' },
      definition_id: 'platform.agent',
      definition_version: 1,
      title: 'Renamed',
      status: 'active',
      queue_depth: 0,
      created_at: '2026-12-20T00:00:00Z',
      updated_at: '2026-12-20T00:01:00Z',
    }
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      const url = String(input)
      calls.push({
        url,
        method: init?.method ?? '',
        body: typeof init?.body === 'string' ? init.body : null,
        signal: init?.signal ?? null,
      })
      if (url.includes('/history')) {
        return new Response(JSON.stringify({ runs: [], next_cursor: 'next-run' }), { status: 200 })
      }
      if (url.endsWith('/agent/sessions') || url.includes('/agent/sessions?')) {
        return new Response(JSON.stringify({ sessions: [session], next_cursor: 'next-session' }), { status: 200 })
      }
      return new Response(JSON.stringify(session), { status: 200 })
    }) as unknown as FetchLike

    const adapter = createAgentAdapter({ baseUrl: '/api', fetchImpl })
    const controller = new AbortController()
    const page = await adapter.listSessions(
      { scope_type: 'asset', scope_id: 'asset-1', cursor: 'opaque+value', limit: 2 },
      controller.signal,
    )
    expect(page.sessions[0]?.id).toBe('s/1')
    expect(page.next_cursor).toBe('next-session')
    expect(calls[0]).toEqual({
      url: '/api/agent/sessions?scope_type=asset&scope_id=asset-1&cursor=opaque%2Bvalue&limit=2',
      method: 'GET',
      body: null,
      signal: controller.signal,
    })

    const sessionRead = await adapter.getSession('s/1')
    expect(sessionRead.title).toBe('Renamed')
    expect(calls[1]?.url).toBe('/api/agent/sessions/s%2F1')

    const history = await adapter.sessionHistory('s/1', { limit: 5, cursor: 'c' })
    expect(history.next_cursor).toBe('next-run')
    expect(calls[2]?.url).toBe('/api/agent/sessions/s%2F1/history?limit=5&cursor=c')

    const renamed = await adapter.renameSession('s/1', ' 新标题 ')
    expect(renamed.id).toBe('s/1')
    expect(calls[3]?.method).toBe('PATCH')
    expect(calls[3]?.url).toBe('/api/agent/sessions/s%2F1')
    expect(calls[3]?.body).toBe(JSON.stringify({ title: ' 新标题 ' }))

    const empty = await adapter.listSessions()
    expect(calls[4]?.url).toBe('/api/agent/sessions')
    expect(empty.sessions.length).toBe(1)
    // omitted optional query values are not serialised as "undefined"
    await adapter.sessionHistory('s/1', { cursor: '', limit: undefined })
    expect(calls[5]?.url).toBe('/api/agent/sessions/s%2F1/history')
  })

  test('SSE 解析允许 CRLF 跨 chunk、无尾空行，且不把取消异常泄漏出端口', async () => {
    const encoder = new TextEncoder()
    const chunks = [
      'event: text_delta\r',
      '\ndata: {"seq":1,"run_id":"r-1","kind":"text_delta","at":"2026-12-20T00:00:01Z","text":"he"}\r\n\r',
      '\ndata: {"seq":2,"run_id":"r-1","kind":"text_delta","at":"2026-12-20T00:00:02Z","text":"llo"}',
    ]
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        for (const chunk of chunks) controller.enqueue(encoder.encode(chunk))
        controller.close()
      },
    })
    const fetchImpl = (async () =>
      new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })) as unknown as FetchLike
    const adapter = createAgentAdapter({ fetchImpl })
    const events = []
    for await (const event of adapter.streamRunEvents('r-1', null, new AbortController().signal)) {
      events.push(event)
    }
    expect(events.map((event) => event.text)).toEqual(['he', 'llo'])

    const aborted = new AbortController()
    aborted.abort()
    const cancelledBody = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.error(new DOMException('The operation was aborted.', 'AbortError'))
      },
    })
    const cancelledFetch = (async () =>
      new Response(cancelledBody, { status: 200 })) as unknown as FetchLike
    const cancelled = createAgentAdapter({ fetchImpl: cancelledFetch })
    const seen = []
    for await (const event of cancelled.streamRunEvents('r-1', null, aborted.signal)) seen.push(event)
    expect(seen.length).toBe(0)
  })
})
