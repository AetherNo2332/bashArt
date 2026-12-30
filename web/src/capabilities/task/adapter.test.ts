import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createTaskAdapter } from './adapter'
import type {
  TaskHandleDTO,
  TaskLogPageDTO,
  TaskListPageDTO,
  TaskProviderQueryDTO,
  TaskRetryAuthorizationDTO,
  TaskSnapshotDTO,
} from './contracts'

interface RecordedCall {
  url: string
  init: RequestInit
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function makeFetch(handler: (url: string, init: RequestInit) => Response | Promise<Response>) {
  const calls: RecordedCall[] = []
  const fetchImpl = (async (input: string, init?: RequestInit) => {
    const url = String(input)
    const requestInit = init ?? {}
    calls.push({ url, init: requestInit })
    return handler(url, requestInit)
  }) as unknown as FetchLike
  return { fetchImpl, calls }
}

const sampleListPage: TaskListPageDTO = {
  items: [
    {
      id: 'task-1',
      type: 'canvas_image',
      capability: 'image',
      operation: 'generate',
      consumer_kind: 'canvas',
      target_kind: 'canvas',
      target_id: 'canvas-1',
      logical_model_id: 'lm-1',
      model: 'mock-image',
      status: 'succeeded',
      stage: 'done',
      progress: 100,
      attempts: 1,
      resources: [{ id: 'res-1', kind: 'image', name: 'out.png' }],
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:01:00Z',
    },
  ],
  total: 1,
  page: 1,
  page_size: 20,
}

const sampleSnapshot: TaskSnapshotDTO = {
  id: 'task-1',
  user_id: 'user-1',
  type: 'canvas_image',
  consumer_kind: 'canvas',
  target_kind: 'canvas',
  target_id: 'canvas-1',
  execution: { status: 'failed', stage: 'failed', progress: 40, attempts: 1, error: 'upstream error' },
  billing: { order_id: 'order-1', status: 'paid', amount: 1000, charged: 0, refunded: 0 },
  resources: [],
  actions: [{ name: 'retry', enabled: true }],
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:01:00Z',
}

const sampleHandle: TaskHandleDTO = {
  task_id: 'task-1',
  order_id: 'order-1',
  status: 'canceled',
  replayed: false,
}

const sampleRetry: TaskRetryAuthorizationDTO = {
  task_id: 'task-1',
  order_id: 'order-1',
  status: 'failed',
  max_charge_microcredits: 2_500_000,
}

const sampleLogPage: TaskLogPageDTO = {
  items: [
    {
      id: 'log-1',
      level: 'error',
      message: 'provider timeout',
      payload: { code: 'timeout' },
      created_at: '2026-01-01T00:02:00Z',
    },
  ],
  total: 1,
  page: 1,
  page_size: 50,
}

const sampleProviderQuery: TaskProviderQueryDTO = {
  task_id: 'task-1',
  source: 'local_task_snapshot',
  status: 'running',
  stage: 'provider_accepted',
  attempts: 1,
  provider_request_id: 'prov-1',
  provider_cancel_status: 'requested',
  cancel_requested: true,
  cancel_reason: 'owner changed mind',
  updated_at: '2026-01-01T00:01:00Z',
}

describe('capabilities/task adapter：真实路由', () => {
  test('listTasks 序列化全部查询参数，保留 credentials、signal 与原始页面 DTO', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = makeFetch(() => jsonResponse(sampleListPage))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })
    const query = {
      status: 'canceled',
      canvas_id: 'canvas/a',
      target_kind: 'canvas',
      target_id: 'canvas/a',
      consumer_kind: 'canvas',
      type: 'canvas_image',
      capability: 'image',
      logical_model_id: 'lm-1',
      model: 'mock-image',
      page: 2,
      page_size: 20,
    } as const
    const result = await adapter.listTasks({ ...query }, signal)
    expect(result).toEqual(sampleListPage)
    expect(calls).toHaveLength(1)
    const call = calls[0]!
    expect(call.init.method).toBe('GET')
    expect(call.init.credentials).toBe('include')
    expect(call.init.signal).toBe(signal)
    expect(call.init.body).toBeUndefined()
    const url = new URL(call.url, 'http://localhost')
    expect(url.pathname).toBe('/api/tasks')
    expect(Object.fromEntries(url.searchParams.entries())).toEqual({
      status: 'canceled',
      canvas_id: 'canvas/a',
      target_kind: 'canvas',
      target_id: 'canvas/a',
      consumer_kind: 'canvas',
      type: 'canvas_image',
      capability: 'image',
      logical_model_id: 'lm-1',
      model: 'mock-image',
      page: '2',
      page_size: '20',
    })
  })

  test('listTasks 省略空可选字段；baseUrl 尾部斜杠规范化；未给 baseUrl 时保持相对路径', async () => {
    const { fetchImpl, calls } = makeFetch(() => jsonResponse({ ...sampleListPage, items: [] }))
    const adapter = createTaskAdapter({ baseUrl: '/api/', fetchImpl })
    await adapter.listTasks({ status: 'succeeded', canvas_id: '', page: 0 })
    expect(calls[0]?.url).toBe('/api/tasks?status=succeeded&page=0')

    const { fetchImpl: bareFetch, calls: bareCalls } = makeFetch(() =>
      jsonResponse({ ...sampleListPage, items: [] }),
    )
    await createTaskAdapter({ fetchImpl: bareFetch }).listTasks({})
    expect(bareCalls[0]?.url).toBe('/tasks')
  })

  test('adminUserTasks 编码 user_id 并序列化 status/page/page_size，原样返回 TaskListPageDTO', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = makeFetch(() => jsonResponse(sampleListPage))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })

    const page = await adapter.adminUserTasks(
      'u 1/x',
      { status: 'failed', page: 2, page_size: 20 },
      signal,
    )

    expect(page).toEqual(sampleListPage)
    expect(calls[0]?.url).toBe('/api/admin/tasks?user_id=u%201%2Fx&status=failed&page=2&page_size=20')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(signal)
    expect(calls[0]?.init.body).toBeUndefined()
  })

  test('adminUserTasks 省略空 query，空 user_id 不发请求并分类为 invalid', async () => {
    const { fetchImpl, calls } = makeFetch(() => jsonResponse(sampleListPage))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })

    await adapter.adminUserTasks('u1', { status: '', page: undefined })
    expect(calls[0]?.url).toBe('/api/admin/tasks?user_id=u1')

    await expect(adapter.adminUserTasks('   ')).rejects.toMatchObject({
      kind: 'invalid',
      status: 0,
      code: 'task.invalid',
    })
    expect(calls).toHaveLength(1)
  })

  test('adminUserTasks 403 / 未知 code 均走错误分类归一化链', async () => {
    const { fetchImpl } = makeFetch(() => jsonResponse({ code: 'task.forbidden', message: 'denied' }, 403))
    await expect(
      createTaskAdapter({ fetchImpl }).adminUserTasks('u1'),
    ).rejects.toMatchObject({ kind: 'forbidden', status: 403, code: 'task.forbidden' })

    const unknown = makeFetch(() => jsonResponse({ code: 'task.admin.other', message: 'odd' }, 503))
    await expect(
      createTaskAdapter({ fetchImpl: unknown.fetchImpl }).adminUserTasks('u1'),
    ).rejects.toMatchObject({ kind: 'unavailable', status: 503, code: 'task.admin.other' })
  })

  test('snapshot 用编码后的任务 id 调 GET /tasks/{id} 并返回快照 DTO', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = makeFetch(() => jsonResponse(sampleSnapshot))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })
    const result = await adapter.snapshot('a/b?c', signal)
    expect(result).toEqual(sampleSnapshot)
    expect(calls[0]?.url).toBe('/api/tasks/a%2Fb%3Fc')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(signal)
  })

  test('cancel 无 reason 时不发送 body；有 reason 时才发送 {"reason"}；返回 Handle wire 原样', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = makeFetch(() => jsonResponse(sampleHandle))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })

    const first = await adapter.cancel('task-1', undefined, signal)
    expect(first).toEqual(sampleHandle)
    expect(first.status).toBe('canceled')
    expect(calls[0]?.url).toBe('/api/tasks/task-1/cancel')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBeUndefined()
    expect(calls[0]?.init.headers).toBeUndefined()
    expect(calls[0]?.init.signal).toBe(signal)

    await adapter.cancel('task-1', { reason: 'user requested' }, signal)
    expect(calls[1]?.init.body).toBe(JSON.stringify({ reason: 'user requested' }))
    expect(calls[1]?.init.headers).toEqual({ 'Content-Type': 'application/json' })

    // 空 reason 视同不发送 body（后端允许空 body 或 {"reason": "..."}）。
    await adapter.cancel('task-1', { reason: '' }, signal)
    expect(calls[2]?.init.body).toBeUndefined()
  })

  test('retry 只 POST /tasks/{id}/retry 且无 body，原样返回 RetryAuthorization（不是重排队回执）', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = makeFetch(() => jsonResponse(sampleRetry))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })
    const result = await adapter.retry('task-1', signal)
    expect(result).toEqual(sampleRetry)
    expect(result.max_charge_microcredits).toBe(2_500_000)
    expect(calls).toHaveLength(1)
    expect(calls[0]?.url).toBe('/api/tasks/task-1/retry')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBeUndefined()
    expect(calls[0]?.init.headers).toBeUndefined()
    expect(calls[0]?.init.signal).toBe(signal)
  })

  test('rescueMedia 只 POST /tasks/{id}/recover-media 且无 body，原样返回重存回执（不是重排队回执）', async () => {
    const signal = new AbortController().signal
    const rescueResult = {
      task_id: 'task-1',
      status: 'recovered' as const,
      replayed: false,
      resource: { id: 'res-1', kind: 'image', role: 'output', name: 'out.png' },
    }
    const { fetchImpl, calls } = makeFetch(() => jsonResponse(rescueResult))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })
    const result = await adapter.rescueMedia('task-1', signal)
    expect(result).toEqual(rescueResult)
    expect(calls).toHaveLength(1)
    expect(calls[0]?.url).toBe('/api/tasks/task-1/recover-media')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBeUndefined()
    expect(calls[0]?.init.signal).toBe(signal)
  })

  test('空任务 id 不发请求并分类为 invalid', async () => {
    const { fetchImpl, calls } = makeFetch(() => jsonResponse(sampleSnapshot))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })
    for (const call of [
      () => adapter.snapshot('  '),
      () => adapter.logs(' '),
      () => adapter.queryProvider(''),
      () => adapter.cancel(''),
      () => adapter.retry(' '),
      () => adapter.rescueMedia(' '),
    ]) {
      await expect(call()).rejects.toMatchObject({
        kind: 'invalid',
        code: 'task.invalid',
        status: 0,
      })
    }
    expect(calls).toHaveLength(0)
  })

  test('logs 走 GET /tasks/{id}/logs，仅序列化给出的 page/page_size，任务 id 编码并保留 signal', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = makeFetch(() => jsonResponse(sampleLogPage))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })

    const result = await adapter.logs('task/a', { page: 1, page_size: 100 }, signal)
    expect(result).toEqual(sampleLogPage)
    expect(calls[0]?.url).toBe('/api/tasks/task%2Fa/logs?page=1&page_size=100')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(signal)
    expect(calls[0]?.init.body).toBeUndefined()

    // 省略 query 时不发送分页参数，由后端套用唯一默认值。
    await adapter.logs('task-1')
    expect(calls[1]?.url).toBe('/api/tasks/task-1/logs')
    await adapter.logs('task-1', { page: 2 })
    expect(calls[2]?.url).toBe('/api/tasks/task-1/logs?page=2')
  })

  test('queryProvider 只发 GET /tasks/{id}/provider-query（无 body），原样返回本地事实 DTO', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = makeFetch(() => jsonResponse(sampleProviderQuery))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })

    const result = await adapter.queryProvider('task/1', signal)
    expect(result).toEqual(sampleProviderQuery)
    expect(calls).toHaveLength(1)
    expect(calls[0]?.url).toBe('/api/tasks/task%2F1/provider-query')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.body).toBeUndefined()
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(signal)
  })
})

describe('capabilities/task adapter：错误分类', () => {
  const cases: Array<[number, string, string]> = [
    [401, 'task.unauthenticated', 'unauthenticated'],
    [403, 'task.forbidden', 'forbidden'],
    [404, 'task.not_found', 'not_found'],
    [404, 'task.route', 'not_found'],
    [409, 'task.conflict', 'conflict'],
    [409, 'task.fingerprint_mismatch', 'conflict'],
    [409, 'task.charge_limit_exceeded', 'conflict'],
    [409, 'task.retry_cap_unavailable', 'conflict'],
    [409, 'task.media_recovery_refunded', 'conflict'],
    [409, 'task.recovery_state_conflict', 'conflict'],
    [409, 'task.recovery_idempotency_conflict', 'conflict'],
    [403, 'task.insufficient_credits', 'forbidden'],
    [503, 'task.recovery_unavailable', 'unavailable'],
    [400, 'task.invalid', 'invalid'],
    [400, 'task.page', 'invalid'],
    [400, 'task.page_size', 'invalid'],
    [400, 'task.body', 'invalid'],
    [413, 'task.body_too_large', 'invalid'],
    [405, 'task.method', 'method'],
    [503, 'task.billing_unavailable', 'unavailable'],
    [500, 'task.internal', 'unknown'],
  ]

  for (const [status, code, kind] of cases) {
    test(`${code} (${status}) → ${kind}，保留 status / 原始 code / message`, async () => {
      const { fetchImpl } = makeFetch(() => jsonResponse({ code, message: 'classified failure' }, status))
      const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })
      await expect(adapter.snapshot('task-1')).rejects.toMatchObject({
        kind,
        status,
        code,
        message: 'classified failure',
      })
    })
  }

  test('仅凭 HTTP 状态兜底分类（未知 code / 无 code 错误体）', async () => {
    const checks: Array<[number, string]> = [
      [400, 'invalid'],
      [401, 'unauthenticated'],
      [403, 'forbidden'],
      [404, 'not_found'],
      [405, 'method'],
      [409, 'conflict'],
      [503, 'unavailable'],
      [418, 'unknown'],
      [500, 'unknown'],
    ]
    for (const [status, kind] of checks) {
      const { fetchImpl } = makeFetch(() => jsonResponse({ message: 'plain' }, status))
      const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })
      await expect(adapter.retry('task-1')).rejects.toMatchObject({
        kind,
        status,
        code: '',
        message: 'plain',
      })
    }
  })

  test('AbortError → aborted；传输失败 → network', async () => {
    const aborting = (async () => {
      const error = new Error('The operation was aborted')
      error.name = 'AbortError'
      throw error
    }) as unknown as FetchLike
    await expect(
      createTaskAdapter({ baseUrl: '/api', fetchImpl: aborting }).listTasks({}),
    ).rejects.toMatchObject({ kind: 'aborted', status: 0, code: '' })

    const failing = (async () => {
      throw new TypeError('Failed to fetch')
    }) as unknown as FetchLike
    await expect(
      createTaskAdapter({ baseUrl: '/api', fetchImpl: failing }).cancel('task-1'),
    ).rejects.toMatchObject({ kind: 'network', status: 0, code: '', message: 'Failed to fetch' })
  })
})

const samplePolicyWire = {
  worker_concurrency: 8,
  active_task_limit: 5,
  image_timeout_minutes: 8,
  text_timeout_minutes: 8,
  audio_timeout_minutes: 8,
  video_timeout_minutes: 60,
  default_timeout_minutes: 10,
}

const samplePolicy = {
  workerConcurrency: 8,
  activeTaskLimit: 5,
  imageTimeoutMinutes: 8,
  textTimeoutMinutes: 8,
  audioTimeoutMinutes: 8,
  videoTimeoutMinutes: 60,
  defaultTimeoutMinutes: 10,
}

describe('task.policy 管理员策略轴', () => {
  test('getPolicy 调 GET /admin/policy 并把 {policy, revision} 投影为 camelCase 快照', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = makeFetch(() =>
      jsonResponse({ policy: samplePolicyWire, revision: 4 }),
    )
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })

    const snapshot = await adapter.getPolicy(signal)
    expect(snapshot).toEqual({ policy: samplePolicy, revision: 4 })
    expect(calls[0]?.url).toBe('/api/admin/policy')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(signal)
  })

  test('savePolicy 用 PUT 下发 snake_case 文档 + expected_revision，0 原样保留', async () => {
    const { fetchImpl, calls } = makeFetch(() =>
      jsonResponse({ policy: { ...samplePolicyWire, worker_concurrency: 12 }, revision: 5 }),
    )
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })

    const snapshot = await adapter.savePolicy({ ...samplePolicy, activeTaskLimit: 0 }, 4)
    expect(calls[0]?.url).toBe('/api/admin/policy')
    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.init.headers).toEqual({ 'Content-Type': 'application/json' })
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      policy: { ...samplePolicyWire, active_task_limit: 0 },
      expected_revision: 4,
    })
    expect(snapshot.revision).toBe(5)
    expect(snapshot.policy.workerConcurrency).toBe(12)
  })

  test('resetPolicy 用 POST /admin/policy/reset 携带 expected_revision', async () => {
    const { fetchImpl, calls } = makeFetch(() => jsonResponse({ policy: samplePolicyWire, revision: 6 }))
    const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })

    const snapshot = await adapter.resetPolicy(5)
    expect(calls[0]?.url).toBe('/api/admin/policy/reset')
    expect(calls[0]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({ expected_revision: 5 })
    expect(snapshot.revision).toBe(6)
  })

  test('策略面错误分类：invalid_policy → invalid、revision_conflict → conflict、unavailable → unavailable', async () => {
    const cases: Array<[string, number, string]> = [
      ['task.invalid_policy', 400, 'invalid'],
      ['task.revision_conflict', 409, 'conflict'],
      ['task.unavailable', 503, 'unavailable'],
    ]
    for (const [code, status, kind] of cases) {
      const { fetchImpl } = makeFetch(() => jsonResponse({ code, message: code }, status))
      const adapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })
      await expect(adapter.getPolicy()).rejects.toMatchObject({ kind, status, code })
    }
  })
})
