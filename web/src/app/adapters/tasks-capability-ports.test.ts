import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type {
  TaskAdapter,
  TaskHandleDTO,
  TaskLogPageDTO,
  TaskListItemDTO,
  TaskListPageDTO,
  TaskProviderQueryDTO,
  TaskRetryAuthorizationDTO,
  TaskSnapshotDTO,
} from '@/capabilities/task'
import type { FetchLike } from '@/foundation/http'
import type { TaskFilters } from '@/features/tasks'
import type { TaskCapability } from './tasks-capability-ports'

// 本单测经由 feature 门面加载页面组件；同一 Bun 进程与 UI mount 测试组合运行时，
// 先给 ReactDOM / Radix 一个可用 DOM 宿主，避免 UI 模块在无 DOM 环境提前求值。
const dom = new Window({ url: 'http://localhost:5274/' })
const globalScope = globalThis as unknown as Record<string, unknown>
globalScope.window = dom
globalScope.document = dom.document
globalScope.navigator = dom.navigator
globalScope.HTMLElement = dom.HTMLElement
globalScope.HTMLInputElement = dom.HTMLInputElement
globalScope.Element = dom.Element
globalScope.Node = dom.Node
globalScope.NodeFilter = dom.NodeFilter
globalScope.MutationObserver = dom.MutationObserver
globalScope.getComputedStyle = dom.getComputedStyle.bind(dom)
globalScope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
globalScope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
globalScope.IS_REACT_ACT_ENVIRONMENT = true

const { createTaskAdapter } = await import('@/capabilities/task')
const {
  TaskPortError,
  UnavailablePortError,
  emptyFilters,
} = await import('@/features/tasks')
const { createTasksCapabilityPorts } = await import('./tasks-capability-ports')

type TaskMethod = 'listTasks' | 'snapshot' | 'logs' | 'queryProvider' | 'cancel' | 'retry' | 'rescueMedia'

interface RecordedCalls {
  calls: Array<{ method: TaskMethod; args: unknown[] }>
  capability: TaskCapability
}

const emptyPage: TaskListPageDTO = { items: [], total: 0, page: 1, page_size: 20 }
const emptyLogPage: TaskLogPageDTO = { items: [], total: 0, page: 1, page_size: 50 }
const defaultProviderQuery: TaskProviderQueryDTO = {
  task_id: 'task-1',
  source: 'local_task_snapshot',
  status: 'running',
  stage: 'provider_accepted',
  attempts: 1,
  provider_request_id: 'prov-1',
  provider_cancel_status: 'requested',
  cancel_requested: true,
  cancel_requested_at: '0001-01-01T00:00:00Z',
  cancel_reason: '',
  error: '',
  updated_at: '2026-01-02T00:03:00.000Z',
  completed_at: '0001-01-01T00:00:00Z',
}

function makeFakeCapability(overrides: Partial<TaskCapability> = {}): RecordedCalls {
  const calls: RecordedCalls['calls'] = []
  const capability: TaskCapability = {
    async listTasks(query, signal) {
      calls.push({ method: 'listTasks', args: [query, signal] })
      if (overrides.listTasks) return overrides.listTasks(query, signal)
      return emptyPage
    },
    async snapshot(taskId, signal) {
      calls.push({ method: 'snapshot', args: [taskId, signal] })
      if (overrides.snapshot) return overrides.snapshot(taskId, signal)
      throw new Error('snapshot override missing')
    },
    async logs(taskId, query, signal) {
      calls.push({ method: 'logs', args: [taskId, query, signal] })
      if (overrides.logs) return overrides.logs(taskId, query, signal)
      return emptyLogPage
    },
    async queryProvider(taskId, signal) {
      calls.push({ method: 'queryProvider', args: [taskId, signal] })
      if (overrides.queryProvider) return overrides.queryProvider(taskId, signal)
      return defaultProviderQuery
    },
    async cancel(taskId, req, signal) {
      calls.push({ method: 'cancel', args: [taskId, req, signal] })
      if (overrides.cancel) return overrides.cancel(taskId, req, signal)
      throw new Error('cancel override missing')
    },
    async retry(taskId, signal) {
      calls.push({ method: 'retry', args: [taskId, signal] })
      if (overrides.retry) return overrides.retry(taskId, signal)
      throw new Error('retry override missing')
    },
    async rescueMedia(taskId, signal) {
      calls.push({ method: 'rescueMedia', args: [taskId, signal] })
      if (overrides.rescueMedia) return overrides.rescueMedia(taskId, signal)
      throw new Error('rescueMedia override missing')
    },
  }
  return { calls, capability }
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function listItem(overrides: Partial<TaskListItemDTO> = {}): TaskListItemDTO {
  return {
    id: 'task-1',
    type: 'canvas_image',
    capability: 'image',
    operation: 'generate',
    consumer_kind: 'canvas',
    target_kind: 'canvas',
    target_id: 'canvas-1',
    logical_model_id: 'lm-1',
    model: 'mock-image',
    status: 'failed',
    stage: 'failed',
    progress: 40,
    attempts: 1,
    error: 'upstream failed',
    resources: [],
    created_at: '2026-01-01T00:00:00.000Z',
    updated_at: '2026-01-01T00:01:00.000Z',
    ...overrides,
  }
}

function snapshot(overrides: Partial<TaskSnapshotDTO> = {}): TaskSnapshotDTO {
  return {
    id: 'task-2',
    user_id: 'user-1',
    type: 'canvas_video',
    consumer_kind: 'canvas',
    target_kind: 'canvas',
    target_id: 'canvas-9',
    business_ref: 'biz-9',
    execution: {
      status: 'running',
      stage: 'rendering',
      progress: 75,
      attempts: 2,
      provider_request_id: 'prov-1',
      cancel_requested: true,
      cancel_reason: 'user asked',
      provider_cancel_status: 'requested',
    },
    billing: { order_id: 'order-9', status: 'authorized', amount: 30_000_000, charged: 0, refunded: 0 },
    resources: [{ id: 'res-v', kind: 'video', role: 'output', name: 'clip.mp4' }],
    actions: [
      { name: 'view', enabled: true },
      { name: 'cancel', enabled: true },
    ],
    result: { note: 'raw' },
    created_at: '2026-01-02T00:00:00.000Z',
    updated_at: '2026-01-02T00:03:00.000Z',
    completed_at: '0001-01-01T00:00:00Z',
    ...overrides,
  }
}

describe('tasks-capability-ports：会话与无账号作用域', () => {
  test('无 accountScope（未登录）不发任何目录请求，返回诚实 unavailable', async () => {
    let fetchCalls = 0
    const fetchImpl = (async () => {
      fetchCalls += 1
      return jsonResponse([])
    }) as unknown as FetchLike
    const fake = makeFakeCapability()
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: '   ',
      baseUrl: '/api',
      fetchImpl,
    })

    expect(ports.available).toBe(false)
    expect(ports.unavailable).toBe('unauthenticated')
    expect(ports.accountScope).toBe('')
    expect(ports.availability.list).toBe(false)
    expect(ports.availability.models).toBe(false)
    expect(ports.availability.canvases).toBe(false)

    // 目录读 / 列表读即使被调用也不触网、不触达 capability，只返回空态。
    await expect(ports.meta.listModels()).resolves.toEqual([])
    await expect(ports.meta.listCanvases()).resolves.toEqual([])
    await expect(
      ports.catalog.list(emptyFilters(), { page: 1, pageSize: 20 }),
    ).resolves.toMatchObject({ items: [], total: 0, hasNext: false })
    await expect(ports.actions.retry('task-1')).rejects.toBeInstanceOf(UnavailablePortError)

    expect(fetchCalls).toBe(0)
    expect(fake.calls).toHaveLength(0)
  })

  test('真实 profile userId 作为 accountScope 透出', () => {
    const fake = makeFakeCapability()
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: '  user-42  ',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    expect(ports.accountScope).toBe('user-42')
    expect(ports.available).toBe(true)
    expect(ports.unavailable).toBeNull()
  })
})

describe('tasks-capability-ports：列表映射 / 状态映射 / 分页', () => {
  test('真实列表映射：canceled↔cancelled、查询参数、派生标题与真实字段、不伪造缺省数据', async () => {
    const fake = makeFakeCapability({
      listTasks: async () => ({
        items: [
          listItem({
            status: 'canceled',
            cancel_requested: true,
            provider_cancel_status: 'requested',
            authorized_microcredits: 12_500_000,
            resources: [
              { id: 'res-1', kind: 'image', role: 'output', name: 'out.png' },
              { id: 'res-2', kind: 'unexpected-kind' },
            ],
            error: '',
          }),
        ],
        total: 45,
        page: 2,
        page_size: 20,
      }),
    })
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    const signal = new AbortController().signal
    const filters: TaskFilters = {
      ...emptyFilters(),
      status: 'cancelled',
      canvasId: 'canvas-1',
      kind: 'image',
      modelId: 'lm-1',
      keyword: '  search term  ',
    }
    const page = await ports.catalog.list(filters, { page: 2, pageSize: 20 }, signal)

    expect(fake.calls).toHaveLength(1)
    expect(fake.calls[0]?.method).toBe('listTasks')
    expect(fake.calls[0]?.args[0]).toEqual({
      page: 2,
      page_size: 20,
      canvas_id: 'canvas-1',
      logical_model_id: 'lm-1',
      type: 'canvas_image',
      // 域 cancelled 入参 → 后端 wire canceled；keyword trim 后透传服务端检索。
      status: 'canceled',
      keyword: 'search term',
    })
    expect(fake.calls[0]?.args[1]).toBe(signal)

    expect(page.total).toBe(45)
    expect(page.page).toBe(2)
    expect(page.pageSize).toBe(20)
    expect(page.hasNext).toBe(true)
    const item = page.items[0]!
    expect(item).toMatchObject({
      id: 'task-1',
      title: 'generate',
      status: 'cancelled',
      kind: 'image',
      type: 'canvas_image',
      capability: 'image',
      operation: 'generate',
      consumerKind: 'canvas',
      targetKind: 'canvas',
      targetId: 'canvas-1',
      businessRef: null,
      modelId: 'lm-1',
      modelKey: 'mock-image',
      // 目录名称由 hook 解析；适配器保留真实冻结键，不编造名称。
      modelName: 'mock-image',
      canvasId: 'canvas-1',
      canvasName: 'canvas-1',
      stage: 'failed',
      progress: 40,
      attempts: 1,
      error: null,
      credits: 12.5,
      billing: null,
      cancelRequested: true,
      providerCancelStatus: 'requested',
      prompt: '',
      logs: [],
      rawResult: '',
      actions: [],
    })
    expect(item.sync).toEqual({ mode: null, localOnly: false, available: false })
    expect(item.createdAt).toBe(Date.parse('2026-01-01T00:00:00.000Z'))
    expect(item.updatedAt).toBe(Date.parse('2026-01-01T00:01:00.000Z'))
    expect(item.completedAt).toBeNull()
    expect(item.media).toEqual([
      {
        mediaId: 'res-1',
        kind: 'image',
        url: '',
        thumbUrl: '',
        width: null,
        height: null,
        durationMillis: null,
        label: 'out.png',
        role: 'output',
      },
      {
        mediaId: 'res-2',
        kind: 'other',
        url: '',
        thumbUrl: '',
        width: null,
        height: null,
        durationMillis: null,
        label: 'res-2',
        role: null,
      },
    ])
  })

  test('状态筛选：all 不带 status；succeeded / failed 直传；cancelled 传 wire canceled；kind 映射到 type', async () => {
    const fake = makeFakeCapability()
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    const pageReq = { page: 1, pageSize: 20 }
    await ports.catalog.list(emptyFilters(), pageReq)
    await ports.catalog.list({ ...emptyFilters(), status: 'succeeded', kind: 'video' }, pageReq)
    await ports.catalog.list({ ...emptyFilters(), status: 'failed', kind: 'agent_model_step' }, pageReq)
    await ports.catalog.list({ ...emptyFilters(), status: 'cancelled', kind: 'agent' }, pageReq)
    const queries = fake.calls.map((call) => call.args[0])
    expect(queries).toEqual([
      { page: 1, page_size: 20 },
      { page: 1, page_size: 20, type: 'canvas_video', status: 'succeeded' },
      { page: 1, page_size: 20, type: 'agent_model_step', status: 'failed' },
      { page: 1, page_size: 20, type: 'agent_run', status: 'canceled' },
    ])
  })

  test('active 降级：分别查询 queued / running 并合并当页，total 相加、hasNext 取或', async () => {
    const fake = makeFakeCapability({
      listTasks: async (query) => {
        if (query.status === 'queued') {
          return {
            items: [
              listItem({
                id: 'q-new',
                status: 'queued',
                created_at: '2026-01-03T00:00:00.000Z',
                updated_at: '2026-01-03T00:00:00.000Z',
              }),
              listItem({
                id: 'q-old',
                status: 'queued',
                created_at: '2026-01-01T00:00:00.000Z',
                updated_at: '2026-01-01T00:00:00.000Z',
              }),
            ],
            total: 25,
            page: 1,
            page_size: 20,
          }
        }
        return {
          items: [
            listItem({
              id: 'r-mid',
              type: 'canvas_video',
              capability: 'video',
              status: 'running',
              created_at: '2026-01-02T00:00:00.000Z',
              updated_at: '2026-01-02T00:00:00.000Z',
            }),
          ],
          total: 5,
          page: 1,
          page_size: 20,
        }
      },
    })
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    const page = await ports.catalog.list(
      { ...emptyFilters(), status: 'active', canvasId: 'canvas-1' },
      { page: 1, pageSize: 20 },
    )
    expect(fake.calls.map((call) => call.args[0])).toEqual([
      { page: 1, page_size: 20, canvas_id: 'canvas-1', status: 'queued' },
      { page: 1, page_size: 20, canvas_id: 'canvas-1', status: 'running' },
    ])
    expect(page.items.map((item) => item.id)).toEqual(['q-new', 'r-mid', 'q-old'])
    expect(page.items.map((item) => item.status)).toEqual(['queued', 'running', 'queued'])
    expect(page.total).toBe(30)
    expect(page.page).toBe(1)
    expect(page.pageSize).toBe(20)
    expect(page.hasNext).toBe(true)

    // 两个来源都没有下一页时 hasNext=false。
    const fakeLast = makeFakeCapability({
      listTasks: async (query) => ({
        items: [listItem({ id: `${query.status}-last`, status: query.status === 'queued' ? 'queued' : 'running' })],
        total: 1,
        page: 1,
        page_size: 20,
      }),
    })
    const lastPorts = createTasksCapabilityPorts(fakeLast.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    const lastPage = await lastPorts.catalog.list(
      { ...emptyFilters(), status: 'active' },
      { page: 1, pageSize: 20 },
    )
    expect(lastPage.hasNext).toBe(false)
    expect(lastPage.total).toBe(2)
  })

  test('未知任务类别映射为 other 且不能作为服务端 kind 过滤条件', async () => {
    const fake = makeFakeCapability({
      listTasks: async () => ({
        items: [listItem({ id: 'x-1', type: 'future_type', capability: 'future', operation: undefined })],
        total: 1,
        page: 1,
        page_size: 20,
      }),
    })
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    const page = await ports.catalog.list(emptyFilters(), { page: 1, pageSize: 20 })
    expect(page.items[0]?.kind).toBe('other')
    expect(page.items[0]?.title).toBe('future_type')

    await expect(
      ports.catalog.list({ ...emptyFilters(), kind: 'other' }, { page: 1, pageSize: 20 }),
    ).rejects.toMatchObject({ kind: 'invalid', code: 'task.invalid' })
  })
})

describe('tasks-capability-ports：快照映射', () => {
  test('快照映射执行 / 计费 / 资源 / actions / 原始结果，缺省合同字段留空而不编造', async () => {
    const fake = makeFakeCapability({
      snapshot: async () => snapshot(),
    })
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    const detail = await ports.catalog.get('task-2')
    expect(detail).toMatchObject({
      id: 'task-2',
      // operation 缺省时派生标题回退 business_ref；快照无 capability / model 字段，保持空。
      title: 'biz-9',
      status: 'running',
      kind: 'video',
      type: 'canvas_video',
      capability: '',
      operation: null,
      consumerKind: 'canvas',
      targetKind: 'canvas',
      targetId: 'canvas-9',
      businessRef: 'biz-9',
      modelId: '',
      modelKey: '',
      modelName: '',
      canvasId: 'canvas-9',
      canvasName: 'canvas-9',
      stage: 'rendering',
      progress: 75,
      attempts: 2,
      error: null,
      credits: 30,
      cancelRequested: true,
      cancelReason: 'user asked',
      providerRequestId: 'prov-1',
      providerCancelStatus: 'requested',
      unbilled: false,
      prompt: '',
      logs: [],
      actions: [
        { name: 'view', enabled: true, reason: null },
        { name: 'cancel', enabled: true, reason: null },
      ],
      createdAt: Date.parse('2026-01-02T00:00:00.000Z'),
      updatedAt: Date.parse('2026-01-02T00:03:00.000Z'),
      completedAt: null,
    })
    expect(detail.billing).toEqual({
      orderId: 'order-9',
      status: 'authorized',
      amountMicrocredits: 30_000_000,
      chargedMicrocredits: 0,
      refundedMicrocredits: 0,
      amountCredits: 30,
      chargedCredits: null,
      refundedCredits: null,
    })
    expect(detail.media).toEqual([
      {
        mediaId: 'res-v',
        kind: 'video',
        url: '',
        thumbUrl: '',
        width: null,
        height: null,
        durationMillis: null,
        label: 'clip.mp4',
        role: 'output',
      },
    ])
    expect(JSON.parse(detail.rawResult)).toEqual({ note: 'raw' })
  })

  test('快照 canceled → cancelled，并保留 disabled retry 的服务端原因', async () => {
    const fake = makeFakeCapability({
      snapshot: async () =>
        snapshot({
          execution: {
            status: 'canceled',
            stage: 'canceled',
            progress: 100,
            attempts: 1,
            error: 'canceled by user',
            cancel_requested: true,
            unbilled: false,
          },
          billing: { order_id: 'order-1', status: 'refunded', amount: 5_000_000, charged: 0, refunded: 5_000_000 },
          actions: [
            {
              name: 'retry',
              enabled: false,
              reason: 'refunded work requires a new authorized submission',
            },
          ],
        }),
    })
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    const detail = await ports.catalog.get('task-2')
    expect(detail.status).toBe('cancelled')
    expect(detail.actions).toEqual([
      {
        name: 'retry',
        enabled: false,
        reason: 'refunded work requires a new authorized submission',
      },
    ])
    // 授权金额取 billing.amount（5,000,000 微积分 = 5 积分），不拿 refunded 充当授权额。
    expect(detail.credits).toBe(5)
    expect(detail.billing).toMatchObject({
      orderId: 'order-1',
      status: 'refunded',
      amountCredits: 5,
      refundedCredits: 5,
    })
  })

  test('快照未知状态 / 缺执行体分类为 invalid，不默认成 active', async () => {
    const fake = makeFakeCapability({
      snapshot: async () => snapshot({ execution: { status: 'paused', stage: '', progress: 0, attempts: 0 } as never }),
    })
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    await expect(ports.catalog.get('task-2')).rejects.toMatchObject({
      kind: 'invalid',
      code: 'task.invalid',
    })
  })
})

describe('tasks-capability-ports：取消回执与重试授权门禁', () => {
  test('取消回执区分“仍在运行 + 已请求取消”与“已取消”；透传可选 reason', async () => {
    const handles: TaskHandleDTO[] = [
      {
        task_id: 'task-1',
        order_id: 'order-1',
        status: 'running',
        replayed: false,
        cancel_requested: true,
        provider_cancel_status: 'requested',
      },
      { task_id: 'task-1', status: 'canceled', replayed: true },
    ]
    const fake = makeFakeCapability({
      cancel: async () => handles.shift() ?? handles[0]!,
    })
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })

    const first = await ports.actions.cancel('task-1')
    expect(first).toEqual({
      taskId: 'task-1',
      status: 'running',
      replayed: false,
      cancelRequested: true,
      providerCancelStatus: 'requested',
    })
    expect(fake.calls[0]?.method).toBe('cancel')
    expect(fake.calls[0]?.args.slice(0, 2)).toEqual(['task-1', undefined])

    const second = await ports.actions.cancel('task-1', { reason: 'user clicked cancel' })
    expect(second).toEqual({
      taskId: 'task-1',
      status: 'cancelled',
      replayed: true,
      cancelRequested: false,
      providerCancelStatus: null,
    })
    expect(fake.calls[1]?.args.slice(0, 2)).toEqual([
      'task-1',
      { reason: 'user clicked cancel' },
    ])
  })

  test('重试只返回授权门禁结果：不产生 TaskItem、不改写状态、不调用快照 / 列表', async () => {
    const auth: TaskRetryAuthorizationDTO = {
      task_id: 'task-1',
      order_id: 'order-1',
      status: 'failed',
      max_charge_microcredits: 2_500_000,
    }
    const fake = makeFakeCapability({
      retry: async () => auth,
      snapshot: async () => snapshot(),
      listTasks: async () => {
        throw new Error('retry gate must not list tasks')
      },
    })
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    const result = await ports.actions.retry('task-1')
    expect(result).toEqual({
      taskId: 'task-1',
      orderId: 'order-1',
      status: 'failed',
      maxChargeMicrocredits: 2_500_000,
      maxChargeCredits: 2.5,
    })
    // 授权结果不是 TaskItem：没有伪造“重排队成功”的状态或任务对象。
    expect('id' in result).toBe(false)
    expect(result.status).toBe('failed')
    expect(fake.calls.map((call) => call.method)).toEqual(['retry'])
    expect(fake.calls[0]?.args.slice(0, 1)).toEqual(['task-1'])
  })

  test('取消被后端拒绝（409 conflict）时归为 TaskPortError，保留分类与 code', async () => {
    const fake = makeFakeCapability({
      cancel: async () => {
        throw {
          kind: 'conflict',
          status: 409,
          code: 'task.conflict',
          message: 'task state does not allow this action',
        }
      },
    })
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
    })
    let caught: unknown
    try {
      await ports.actions.cancel('task-1')
    } catch (err) {
      caught = err
    }
    expect(caught).toBeInstanceOf(TaskPortError)
    expect(caught).toMatchObject({
      kind: 'conflict',
      status: 409,
      code: 'task.conflict',
      message: 'task state does not allow this action',
    })
  })
})

describe('tasks-capability-ports：公共模型 / 画布目录与降级轴', () => {
  test('listModels 走公共 GET /api/models（非 admin），listCanvases 走 GET /api/canvases 并映射选项', async () => {
    const seen: Array<{ url: string; init: RequestInit }> = []
    const fetchImpl = (async (input: string, init?: RequestInit) => {
      const url = String(input)
      const requestInit = init ?? {}
      seen.push({ url, init: requestInit })
      if (url === '/api/models') {
        return jsonResponse([
          { id: 'lm-1', code: 'mock-image', name: 'Mock Image', enabled: true },
          { id: 'lm-2', code: 'model-2', name: '' },
          { id: 'lm-1', code: 'dup', name: 'Duplicate' },
          { id: '', code: 'empty-id' },
          { code: 'missing-id' },
        ])
      }
      if (url === '/api/canvases') {
        return jsonResponse({
          items: [
            { id: 'canvas-1', title: 'Campaign', nodeCount: 3 },
            { id: 'canvas-2', title: '   ' },
            { title: 'missing-id' },
          ],
        })
      }
      throw new Error(`unexpected url ${url}`)
    }) as unknown as FetchLike
    const fake = makeFakeCapability()
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl,
    })
    const signal = new AbortController().signal
    const models = await ports.meta.listModels(signal)
    const canvases = await ports.meta.listCanvases(signal)
    expect(models).toEqual([
      { id: 'lm-1', name: 'Mock Image' },
      { id: 'lm-2', name: 'model-2' },
    ])
    expect(canvases).toEqual([
      { id: 'canvas-1', name: 'Campaign' },
      { id: 'canvas-2', name: 'canvas-2' },
    ])
    expect(seen.map((call) => call.url)).toEqual(['/api/models', '/api/canvases'])
    for (const call of seen) {
      expect(call.init.method).toBe('GET')
      expect(call.init.credentials).toBe('include')
      expect(call.init.signal).toBe(signal)
    }
    // 目录读没有碰 task capability 的四个路由。
    expect(fake.calls).toHaveLength(0)
  })

  test('目录读失败分类化：401 → unauthenticated，网络失败 → network', async () => {
    const fetchImpl = (async (input: string) => {
      if (String(input) === '/api/models') {
        return jsonResponse({ code: 'canvas.unauthenticated', message: 'auth required' }, 401)
      }
      throw new TypeError('Failed to fetch')
    }) as unknown as FetchLike
    const ports = createTasksCapabilityPorts(makeFakeCapability().capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl,
    })
    await expect(ports.meta.listModels()).rejects.toMatchObject({
      kind: 'unauthenticated',
      status: 401,
      code: 'canvas.unauthenticated',
      message: 'auth required',
    })
    await expect(ports.meta.listCanvases()).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
      message: 'Failed to fetch',
    })
  })

  test('新 adapter 覆盖 fallback：日志 / 上游事实 / 重存已接通，导出诊断 / 同步仍诚实降级；未注入 assets 时 access 轴拒绝', async () => {
    const fetchImpl = (async () => jsonResponse([])) as unknown as FetchLike
    const fake = makeFakeCapability({
      rescueMedia: async () => ({
        task_id: 'task-1',
        status: 'recovered',
        replayed: false,
        resource: { id: 'res-1', kind: 'image', role: 'output', name: 'out.png' },
      }),
    })
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl,
    })
    expect(ports.available).toBe(true)
    expect(ports.availability).toMatchObject({
      list: true,
      detail: true,
      cancel: true,
      retryGate: true,
      models: true,
      canvases: true,
      logs: true,
      recoverMedia: true,
      queryProvider: true,
      exportDiagnostics: false,
      sync: false,
      assetsAccess: false,
    })

    // 日志轴：真实调用能力包 logs（第一页 100 条），空页映射为空日志页。
    await expect(ports.catalog.logs('task-1')).resolves.toEqual({
      items: [],
      total: 0,
      page: 1,
      pageSize: 50,
      hasNext: false,
    })
    const logsCall = fake.calls.find((call) => call.method === 'logs')
    expect(logsCall?.args.slice(0, 2)).toEqual(['task-1', { page: 1, page_size: 100 }])

    // 分页参数透传：第二页按请求页读取，适配器不硬编码页码。
    await ports.catalog.logs('task-1', { page: 2, pageSize: 100 })
    const logsCallPage2 = fake.calls.find(
      (call) =>
        call.method === 'logs' &&
        (call.args[1] as { page?: number } | undefined)?.page === 2,
    )
    expect(logsCallPage2?.args.slice(0, 2)).toEqual(['task-1', { page: 2, page_size: 100 }])

    // 上游事实轴：只读本地快照 DTO，映射为真实非空键值；Go 零值时间与空字段不进入展示。
    await expect(ports.actions.queryProvider('task-1')).resolves.toEqual({
      task_id: 'task-1',
      source: 'local_task_snapshot',
      status: 'running',
      stage: 'provider_accepted',
      attempts: '1',
      provider_request_id: 'prov-1',
      provider_cancel_status: 'requested',
      cancel_requested: 'true',
      updated_at: '2026-01-02T00:03:00.000Z',
    })
    expect(fake.calls.filter((call) => call.method === 'queryProvider')).toHaveLength(1)

    // 重存轴：真实调用能力包 rescueMedia，回执映射为域结果（不伪造完整 TaskItem）。
    await expect(ports.actions.recoverMedia('task-1')).resolves.toEqual({
      taskId: 'task-1',
      status: 'recovered',
      replayed: false,
      resource: { id: 'res-1', kind: 'image', role: 'output', name: 'out.png' },
    })

    // 未注入 assets 访问能力：access.resolve 沿用 fallback 诚实拒绝，不伪造直链。
    await expect(ports.access.resolve('res-1', 'file')).rejects.toBeInstanceOf(UnavailablePortError)

    // 仍无端点的动作：拒绝 / 空结果，绝不伪造成功。
    await expect(ports.actions.exportDiagnostics('task-1')).resolves.toBeNull()
    await expect(ports.sync.getSync('task-1')).resolves.toEqual({
      mode: null,
      localOnly: false,
      available: false,
    })
    await expect(ports.sync.setSync('task-1', 'project')).rejects.toBeInstanceOf(
      UnavailablePortError,
    )
    // 只有日志 / 上游事实 / 重存三个真实轴调用过能力包；缺口动作没有调用能力包。
    expect(fake.calls.map((call) => call.method)).toEqual(['logs', 'logs', 'queryProvider', 'rescueMedia'])
  })

  test('access.resolve：注入 assets 能力后按资源 ID + 模式签出，时间串映射为 epoch / null', async () => {
    const fetched: Array<{ id: string; mode: string }> = []
    const fake = makeFakeCapability()
    const ports = createTasksCapabilityPorts(fake.capability, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl: (async () => jsonResponse([])) as unknown as FetchLike,
      assets: {
        resolve: async (resourceId, mode) => {
          fetched.push({ id: resourceId, mode })
          return { url: 'https://files.example/out.png', expires_at: '2026-12-28T01:00:00Z' }
        },
      },
    })
    expect(ports.availability.assetsAccess).toBe(true)
    await expect(ports.access.resolve('res-1', 'file')).resolves.toEqual({
      url: 'https://files.example/out.png',
      expiresAt: Date.parse('2026-12-28T01:00:00Z'),
    })
    await expect(ports.access.resolve('res-2', 'playback')).resolves.toEqual({
      url: 'https://files.example/out.png',
      expiresAt: Date.parse('2026-12-28T01:00:00Z'),
    })
    expect(fetched).toEqual([
      { id: 'res-1', mode: 'file' },
      { id: 'res-2', mode: 'playback' },
    ])
  })
})

describe('tasks-capability-ports：真实 task adapter 贯通', () => {
  test('app adapter + capability adapter：列表 canceled 筛选、映射与重试授权端到端', async () => {
    const seen: Array<{ url: string; method: string }> = []
    const fetchImpl = (async (input: string, init?: RequestInit) => {
      const url = String(input)
      const method = init?.method ?? 'GET'
      seen.push({ url, method })
      const parsed = new URL(url, 'http://localhost')
      if (parsed.pathname === '/api/tasks' && method === 'GET') {
        return jsonResponse({
          items: [
            listItem({
              status: 'canceled',
              authorized_microcredits: 500_000,
              updated_at: '2026-01-05T00:00:00.000Z',
            }),
          ],
          total: 1,
          page: 1,
          page_size: 20,
        })
      }
      if (parsed.pathname === '/api/tasks/task-1/retry' && method === 'POST') {
        return jsonResponse({
          task_id: 'task-1',
          order_id: 'order-1',
          status: 'failed',
          max_charge_microcredits: 1_000_000,
        })
      }
      if (parsed.pathname === '/api/tasks/task-1/cancel' && method === 'POST') {
        return jsonResponse({ task_id: 'task-1', status: 'canceled', replayed: false })
      }
      throw new Error(`unexpected request ${method} ${url}`)
    }) as unknown as FetchLike

    const adapter: TaskAdapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })
    const ports = createTasksCapabilityPorts(adapter, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl,
    })

    const page = await ports.catalog.list(
      { ...emptyFilters(), status: 'cancelled', kind: 'image', modelId: 'lm-1', canvasId: 'canvas-1' },
      { page: 1, pageSize: 20 },
    )
    expect(page.items[0]).toMatchObject({
      id: 'task-1',
      status: 'cancelled',
      kind: 'image',
      credits: 0.5,
    })
    expect(page.hasNext).toBe(false)

    const query = new URL(seen[0]!.url, 'http://localhost').searchParams
    expect(Object.fromEntries(query.entries())).toEqual({
      page: '1',
      page_size: '20',
      canvas_id: 'canvas-1',
      logical_model_id: 'lm-1',
      type: 'canvas_image',
      status: 'canceled',
    })

    const retry = await ports.actions.retry('task-1')
    expect(retry).toEqual({
      taskId: 'task-1',
      orderId: 'order-1',
      status: 'failed',
      maxChargeMicrocredits: 1_000_000,
      maxChargeCredits: 1,
    })
    expect(seen[1]).toEqual({ url: '/api/tasks/task-1/retry', method: 'POST' })

    const cancelled = await ports.actions.cancel('task-1')
    expect(cancelled).toEqual({
      taskId: 'task-1',
      status: 'cancelled',
      replayed: false,
      cancelRequested: false,
      providerCancelStatus: null,
    })
    expect(seen[2]).toEqual({ url: '/api/tasks/task-1/cancel', method: 'POST' })
  })

  test('app adapter + capability adapter：日志映射（最新在前 / 级别归一）与只读上游事实端到端', async () => {
    const seen: Array<{ url: string; method: string }> = []
    const fetchImpl = (async (input: string, init?: RequestInit) => {
      const url = String(input)
      const method = init?.method ?? 'GET'
      seen.push({ url, method })
      const parsed = new URL(url, 'http://localhost')
      if (parsed.pathname === '/api/tasks/task-1/logs' && method === 'GET') {
        return jsonResponse({
          items: [
            {
              id: 'log-3',
              level: 'error',
              message: 'provider timeout',
              payload: { code: 'timeout' },
              created_at: '2026-01-05T00:03:00.000Z',
            },
            {
              id: 'log-2',
              level: 'warn',
              message: 'retrying provider poll',
              created_at: '2026-01-05T00:02:00.000Z',
            },
            {
              id: 'log-1',
              level: 'notice',
              message: 'queued',
              created_at: '2026-01-05T00:01:00.000Z',
            },
            { id: 'log-empty', level: 'info', message: '   ', created_at: '2026-01-05T00:00:00.000Z' },
          ],
          total: 4,
          page: 1,
          page_size: 100,
        })
      }
      if (parsed.pathname === '/api/tasks/task-1/provider-query' && method === 'GET') {
        return jsonResponse({
          task_id: 'task-1',
          source: 'local_task_snapshot',
          status: 'failed',
          stage: 'failed',
          attempts: 2,
          provider_request_id: 'prov-9',
          cancel_requested: false,
          error: 'provider poll timed out',
          updated_at: '2026-01-05T00:04:00.000Z',
          completed_at: '0001-01-01T00:00:00Z',
        })
      }
      throw new Error(`unexpected request ${method} ${url}`)
    }) as unknown as FetchLike

    const adapter: TaskAdapter = createTaskAdapter({ baseUrl: '/api', fetchImpl })
    const ports = createTasksCapabilityPorts(adapter, {
      accountScope: 'user-1',
      baseUrl: '/api',
      fetchImpl,
    })

    const logs = await ports.catalog.logs('task-1')
    expect(logs).toEqual({
      items: [
        { at: Date.parse('2026-01-05T00:03:00.000Z'), level: 'error', message: 'provider timeout' },
        { at: Date.parse('2026-01-05T00:02:00.000Z'), level: 'warn', message: 'retrying provider poll' },
        { at: Date.parse('2026-01-05T00:01:00.000Z'), level: 'info', message: 'queued' },
      ],
      total: 4,
      page: 1,
      pageSize: 100,
      hasNext: true,
    })
    expect(seen[0]?.method).toBe('GET')
    expect(seen[0]?.url).toBe('/api/tasks/task-1/logs?page=1&page_size=100')

    const facts = await ports.actions.queryProvider('task-1')
    expect(facts).toEqual({
      task_id: 'task-1',
      source: 'local_task_snapshot',
      status: 'failed',
      stage: 'failed',
      attempts: '2',
      provider_request_id: 'prov-9',
      error: 'provider poll timed out',
      updated_at: '2026-01-05T00:04:00.000Z',
    })
    expect(seen[1]).toEqual({ url: '/api/tasks/task-1/provider-query', method: 'GET' })
  })
})
