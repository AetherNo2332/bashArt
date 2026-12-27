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

describe('capabilities/agent Session SSE', () => {
  const encoder = new TextEncoder()

  function sessionPayload(
    kind: 'snapshot' | 'state',
    revision: number,
    options: { active?: boolean; messageId?: string } = {},
  ) {
    const active = options.active ?? false
    const messageId = options.messageId ?? 'm-1'
    return {
      kind,
      session_id: 's/1',
      revision,
      at: '2026-12-27T00:00:00Z',
      queue: {
        session_id: 's/1',
        paused: false,
        revision,
        ...(active ? { active_run_id: 'r-1', active_run_message_id: messageId } : {}),
        items: [],
      },
      active_run: active
        ? {
            id: 'r-1',
            session_id: 's/1',
            message_id: messageId,
            scope: { type: 'platform', id: 'self' },
            status: 'pending_approval',
            latest_seq: 4,
            event_count: 3,
            cleanup_pending: false,
            created_at: '2026-12-27T00:00:00Z',
            updated_at: '2026-12-27T00:00:01Z',
          }
        : null,
    }
  }

  function frame(kind: 'snapshot' | 'state', revision: number, options: { active?: boolean } = {}): string {
    return `id: ${revision}\nevent: ${kind}\ndata: ${JSON.stringify(sessionPayload(kind, revision, options))}\n\n`
  }

  /** 一条 JSON 拆成多行 data（在合法 token 边界插入换行）。 */
  function multilineDataPayload(kind: 'snapshot' | 'state', revision: number): string[] {
    const json = JSON.stringify(sessionPayload(kind, revision, { active: true }))
    const cut = json.indexOf(',"revision":')
    expect(cut).toBeGreaterThan(0)
    return [`data: ${json.slice(0, cut + 1)}`, `data: ${json.slice(cut + 1)}`]
  }

  test('Session SSE：忽略 ping 注释/空行，多行 data 与跨 chunk CRLF 解析 snapshot/state，重连带 Last-Event-ID 并在 abort 时释放 reader', async () => {
    const calls: Array<{
      url: string
      method: string
      accept: string | null
      lastEventId: string | null
      signal: AbortSignal | null
    }> = []
    let cancelled = 0
    let attempt = 0
    const snapshotJson = multilineDataPayload('snapshot', 2)
    const firstBody =
      ': ping\r\n\r\n' +
      'id: 2\r\nevent: snapshot\r\n' +
      snapshotJson.join('\r\n') +
      '\r\n\r\n' +
      frame('state', 3, { active: false })
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      attempt += 1
      const headers = new Headers(init?.headers)
      calls.push({
        url: String(input),
        method: init?.method ?? '',
        accept: headers.get('Accept'),
        lastEventId: headers.get('Last-Event-ID'),
        signal: init?.signal ?? null,
      })
      if (attempt === 1) {
        const chunks: string[] = []
        for (let index = 0; index < firstBody.length; index += 17) {
          chunks.push(firstBody.slice(index, index + 17))
        }
        let index = 0
        const body = new ReadableStream<Uint8Array>({
          pull(controller) {
            if (index < chunks.length) controller.enqueue(encoder.encode(chunks[index]!))
            else controller.close()
            index += 1
          },
        })
        return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
      }
      // 第二次连接：发一帧后保持打开，验证 abort 会取消底层流并收尾。
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(encoder.encode(': ping\n\n' + frame('state', 4, { active: true })))
        },
        cancel() {
          cancelled += 1
        },
      })
      return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
    }) as unknown as FetchLike

    const adapter = createAgentAdapter({
      baseUrl: '/api',
      fetchImpl,
      sleep: async () => {},
    })
    const controller = new AbortController()
    const events = []
    for await (const event of adapter.subscribeSessionEvents('s/1', null, controller.signal)) {
      events.push(event)
      if (events.length === 3) controller.abort()
    }

    expect(events.map((event) => [event.kind, event.revision])).toEqual([
      ['snapshot', 2],
      ['state', 3],
      ['state', 4],
    ])
    expect(events[0]?.queue).toMatchObject({ session_id: 's/1', revision: 2, active_run_id: 'r-1' })
    expect(events[0]?.active_run).toMatchObject({
      id: 'r-1',
      message_id: 'm-1',
      status: 'pending_approval',
    })
    expect(events[1]?.active_run).toBeNull()
    expect(events[2]?.active_run?.id).toBe('r-1')

    expect(calls.map((call) => [call.url, call.method, call.accept, call.lastEventId])).toEqual([
      ['/api/agent/sessions/s%2F1/events', 'GET', 'text/event-stream', null],
      ['/api/agent/sessions/s%2F1/events', 'GET', 'text/event-stream', '3'],
    ])
    expect(calls[0]?.signal).toBe(controller.signal)
    expect(cancelled).toBe(1)
  })

  test('Session SSE 重连退避严格 500→1s→2s→4s→8s→10s 封顶（无抖动），403/404 不重连', async () => {
    const sleeps: number[] = []
    const controller = new AbortController()
    let calls = 0
    const fetchImpl = (async () => {
      calls += 1
      // 5xx / 网络失败都是可重试错误；第 3 次用 503 错误体走 HTTP 分类。
      if (calls === 3) {
        return new Response(JSON.stringify({ error: 'agent_unavailable' }), {
          status: 503,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      throw new Error('network down')
    }) as unknown as FetchLike
    const adapter = createAgentAdapter({
      baseUrl: '/api',
      fetchImpl,
      sleep: async (ms, signal) => {
        sleeps.push(ms)
        if (sleeps.length === 7) controller.abort()
        if (signal.aborted) return
      },
    })
    for await (const _event of adapter.subscribeSessionEvents('s/1', null, controller.signal)) {
      // no frames
    }
    expect(sleeps).toEqual([500, 1000, 2000, 4000, 8000, 10000, 10000])
    expect(calls).toBe(7)

    for (const [status, code, kind] of [
      [404, 'session_not_found', 'not_found'],
      [403, 'forbidden', 'forbidden'],
    ] as const) {
      let fatalCalls = 0
      const fatalSleeps: number[] = []
      const fatalAdapter = createAgentAdapter({
        baseUrl: '/api',
        fetchImpl: (async () => {
          fatalCalls += 1
          return new Response(JSON.stringify({ error: code }), {
            status,
            headers: { 'Content-Type': 'application/json' },
          })
        }) as unknown as FetchLike,
        sleep: async (ms) => {
          fatalSleeps.push(ms)
        },
      })
      await expect(
        (async () => {
          for await (const _event of fatalAdapter.subscribeSessionEvents(
            's/1',
            null,
            new AbortController().signal,
          )) {
            // consume
          }
        })(),
      ).rejects.toMatchObject({ kind, status, code })
      expect(fatalCalls).toBe(1)
      expect(fatalSleeps).toEqual([])
    }
  })

  test('Session SSE：收到 snapshot 归零退避、初始 lastEventId 与重连 Last-Event-ID 头、abort 中断重试 sleep 且预取消不发请求', async () => {
    const sleeps: number[] = []
    const headers: Array<string | null> = []
    const controller = new AbortController()
    let attempt = 0
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      attempt += 1
      headers.push(new Headers(init?.headers).get('Last-Event-ID'))
      if (attempt === 2) {
        return new Response(frame('snapshot', 5, { active: true }), {
          status: 200,
          headers: { 'Content-Type': 'text/event-stream' },
        })
      }
      if (attempt === 1 || attempt === 3) throw new Error('blip')
      throw new Error('unexpected attempt')
    }) as unknown as FetchLike
    const adapter = createAgentAdapter({
      baseUrl: '/api',
      fetchImpl,
      sleep: async (ms, signal) => {
        sleeps.push(ms)
        // 第 3 次退避等待时中止：验证循环在 sleep 返回后立即停止且不再发起请求。
        if (sleeps.length === 3) controller.abort()
        if (signal.aborted) return
      },
    })
    const events = []
    for await (const event of adapter.subscribeSessionEvents('s/1', '9', controller.signal)) {
      events.push(event)
    }
    // attempt1 失败 → 500；attempt2 snapshot(id 5) 归零 → 流结束等 500；attempt3 失败 → 1000 → abort。
    expect(sleeps).toEqual([500, 500, 1000])
    expect(headers).toEqual(['9', '9', '5'])
    expect(events.map((event) => [event.kind, event.revision])).toEqual([['snapshot', 5]])
    expect(attempt).toBe(3)

    let preAbortedCalls = 0
    const preAborted = new AbortController()
    preAborted.abort()
    const preAdapter = createAgentAdapter({
      baseUrl: '/api',
      fetchImpl: (async () => {
        preAbortedCalls += 1
        return new Response('', { status: 200 })
      }) as unknown as FetchLike,
    })
    const seen = []
    for await (const event of preAdapter.subscribeSessionEvents('s/1', null, preAborted.signal)) {
      seen.push(event)
    }
    expect(seen).toEqual([])
    expect(preAbortedCalls).toBe(0)
  })

  test('Session SSE abort 立即结束等待中的 reader 并取消底层流（无需等数据 / 超时）', async () => {
    let cancelled = 0
    const controller = new AbortController()
    const fetchImpl = (async () => {
      const body = new ReadableStream<Uint8Array>({
        start() {
          // 保持打开、不推任何帧。
        },
        cancel() {
          cancelled += 1
        },
      })
      return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
    }) as unknown as FetchLike
    const adapter = createAgentAdapter({ baseUrl: '/api', fetchImpl })
    const consuming = (async () => {
      let count = 0
      for await (const _event of adapter.subscribeSessionEvents('s/1', null, controller.signal)) {
        count += 1
      }
      return count
    })()
    await new Promise((resolve) => setTimeout(resolve, 20))
    const abortedAt = Date.now()
    controller.abort()
    const finished = await Promise.race([
      consuming,
      new Promise<'timeout'>((resolve) => setTimeout(() => resolve('timeout'), 500)),
    ])
    expect(finished).toBe(0)
    expect(Date.now() - abortedAt).toBeLessThan(400)
    expect(cancelled).toBe(1)
  })
})
