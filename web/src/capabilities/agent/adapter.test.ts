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

  test('sendMessage 上送正文 idempotency_key 并透传 Idempotency-Key 头', async () => {
    let body: unknown
    let header = ''
    const fetchImpl = (async (_input: URL | RequestInfo, init?: RequestInit) => {
      body = init?.body ? JSON.parse(String(init.body)) : null
      header = new Headers(init?.headers).get('Idempotency-Key') ?? ''
      return new Response(
        JSON.stringify({ session_id: 's1', message_id: 'm1', revision: 1, replayed: false }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }) as unknown as FetchLike
    const adapter = createAgentAdapter({ baseUrl: '/api', fetchImpl })
    const result = await adapter.sendMessage({
      scope: { type: 'platform', id: 'self' },
      idempotency_key: 'idem-fixed',
      text: 'hello',
      selections: [],
      skill_ids: [],
      queue_mode: 'queue',
    })
    expect(result.session_id).toBe('s1')
    expect(body).toMatchObject({ idempotency_key: 'idem-fixed', text: 'hello' })
    expect(header).toBe('idem-fixed')
  })

  test('listModels 调公共 GET /api/models 并原样返回目录；未登录失败分类为 unauthenticated', async () => {
    const calls: Array<{ url: string; method: string; accept: string | null }> = []
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      const url = String(input)
      calls.push({
        url,
        method: init?.method ?? '',
        accept: new Headers(init?.headers).get('Accept'),
      })
      if (url === '/api/models' && calls.length === 1) {
        return new Response(
          JSON.stringify([
            { id: 'm1', code: 'text-a', name: 'Text A', capability: 'text', enabled: true, sort_order: 1 },
          ]),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      return new Response(JSON.stringify({ error: 'unauthorized' }), {
        status: 401,
        headers: { 'Content-Type': 'application/json' },
      })
    }) as unknown as FetchLike
    const adapter = createAgentAdapter({ baseUrl: '/api', fetchImpl })
    const models = await adapter.listModels()
    expect(calls[0]).toEqual({ url: '/api/models', method: 'GET', accept: 'application/json' })
    expect(models.map((item) => item.code)).toEqual(['text-a'])

    const denied = createAgentAdapter({ baseUrl: '/api', fetchImpl })
    await expect(denied.listModels()).rejects.toMatchObject({ kind: 'unauthenticated', status: 401 })
  })

  test('streamRunEvents 透传 after 游标、错误体公开 reason 分类且预取消不发起请求', async () => {
    const urls: string[] = []
    const fetchImpl = (async (input: URL | RequestInfo) => {
      const url = String(input)
      urls.push(url)
      if (url.includes('/r-missing/events')) {
        return new Response(JSON.stringify({ error: 'run_not_found' }), {
          status: 404,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      return new Response(
        'event: terminal\ndata: {"seq":4,"run_id":"r-1","kind":"terminal","at":"2026-12-20T00:00:04Z","status":"canceled"}\n\n',
        { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
      )
    }) as unknown as FetchLike
    const adapter = createAgentAdapter({ baseUrl: '/api', fetchImpl })
    const events = []
    for await (const event of adapter.streamRunEvents('r-1', 3, new AbortController().signal)) {
      events.push(event)
    }
    expect(urls[0]).toBe('/api/agent/runs/r-1/events?after=3')
    expect(events[0]?.kind).toBe('terminal')

    await expect(
      (async () => {
        for await (const _event of adapter.streamRunEvents(
          'r-missing',
          null,
          new AbortController().signal,
        )) {
          // consume
        }
      })(),
    ).rejects.toMatchObject({ kind: 'not_found', status: 404, code: 'run_not_found' })

    const controller = new AbortController()
    controller.abort()
    const before = urls.length
    for await (const _event of adapter.streamRunEvents('r-1', null, controller.signal)) {
      // consume
    }
    expect(urls.length).toBe(before)
  })

  test('会话只读投影对齐 wire 路径：messages 分页 query、context 与 trace', async () => {
    const calls: Array<{ url: string; method: string; signal: AbortSignal | null }> = []
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      const url = String(input)
      calls.push({ url, method: init?.method ?? '', signal: init?.signal ?? null })
      if (url.includes('/messages')) {
        return new Response(
          JSON.stringify({
            messages: [
              {
                id: 'm1',
                session_id: 's/1',
                kind: 'user',
                author: 'user',
                text: 'hello',
                created_at: '2026-12-20T00:00:00Z',
                status: 'completed',
              },
            ],
            next_cursor: 'next-msg',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (url.endsWith('/context')) {
        return new Response(
          JSON.stringify({
            session_id: 's/1',
            measured: true,
            used: 500,
            budget: 2000,
            remaining: 1500,
            cache_hit_ratio: 0.1,
            source: 'provider',
            run_id: 'r1',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (url.endsWith('/trace')) {
        return new Response(
          JSON.stringify({
            session_id: 's/1',
            scope: 'run_total',
            rows: [],
            stats: { requests: 0, total_used: 0, cache_hit_ratio: null },
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      return new Response(JSON.stringify({ error: 'not_found' }), {
        status: 404,
        headers: { 'Content-Type': 'application/json' },
      })
    }) as unknown as FetchLike
    const adapter = createAgentAdapter({ baseUrl: '/api', fetchImpl })
    const controller = new AbortController()

    const page = await adapter.sessionMessages('s/1', { limit: 200, cursor: 'a+b' }, controller.signal)
    expect(page.messages[0]?.text).toBe('hello')
    expect(page.next_cursor).toBe('next-msg')
    const context = await adapter.getSessionContext('s/1', controller.signal)
    expect(context.measured).toBe(true)
    const trace = await adapter.getSessionTrace('s/1', controller.signal)
    expect(trace.scope).toBe('run_total')
    expect(calls).toEqual([
      {
        url: '/api/agent/sessions/s%2F1/messages?limit=200&cursor=a%2Bb',
        method: 'GET',
        signal: controller.signal,
      },
      { url: '/api/agent/sessions/s%2F1/context', method: 'GET', signal: controller.signal },
      { url: '/api/agent/sessions/s%2F1/trace', method: 'GET', signal: controller.signal },
    ])

    // 省略 query 时不产生空参数；服务端 not_found 归一到分类错误。
    await adapter.sessionMessages('s/1')
    expect(calls[3]?.url).toBe('/api/agent/sessions/s%2F1/messages')
    await expect(adapter.getSessionTrace('s/1')).resolves.toMatchObject({ rows: [] })
    const denied = createAgentAdapter({
      baseUrl: '/api',
      fetchImpl: (async () =>
        new Response(JSON.stringify({ error: 'session_not_found' }), {
          status: 404,
          headers: { 'Content-Type': 'application/json' },
        })) as unknown as FetchLike,
    })
    await expect(denied.getSessionContext('missing')).rejects.toMatchObject({
      kind: 'not_found',
      status: 404,
    })
  })
})
