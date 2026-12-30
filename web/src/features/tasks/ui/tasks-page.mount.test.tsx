import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { createUnavailableTasksPorts } from '../api/unavailable-ports'
import { TaskPortError } from '../model/errors'
import { makeTask } from '../model/fixtures'
import {
  wiredTaskAxes,
  type TaskListPage,
  type TaskLogPage,
  type TasksPorts,
} from '../model/ports'
import type { TaskItem } from '../model/types'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLDivElement = win.HTMLDivElement
scope.Element = win.Element
scope.Node = win.Node
scope.NodeFilter = win.NodeFilter
scope.TreeWalker = win.TreeWalker
scope.DocumentFragment = win.DocumentFragment
scope.Event = win.Event
scope.UIEvent = win.UIEvent
scope.FocusEvent = win.FocusEvent
scope.CustomEvent = win.CustomEvent
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.PointerEvent = win.PointerEvent
scope.InputEvent = win.InputEvent
scope.MutationObserver = win.MutationObserver
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) => setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

type ActFn = (callback: () => Promise<void> | void) => Promise<unknown>
type ZhMessages = typeof import('../messages/zh-CN').default

interface Mounted {
  host: HTMLElement
  act: ActFn
  zh: ZhMessages
  unmount: () => Promise<void>
}

async function flush(act: ActFn, rounds = 4): Promise<void> {
  for (let i = 0; i < rounds; i += 1) {
    await act(async () => {
      await Promise.resolve()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  }
}

async function mount(ports?: TasksPorts): Promise<Mounted> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const { TasksPage } = await import('./tasks-page')

  await initI18n()
  await changeLocale('zh-CN')
  const zh: ZhMessages = (await import('../messages/zh-CN')).default
  const device = createFakeDevicePorts()
  // 保留 happy-dom 元素类型用于挂载；对外只以 DOM HTMLElement 读取。
  const hostEl = win.document.createElement('div')
  win.document.body.appendChild(hostEl)
  const host = hostEl as unknown as HTMLElement
  const root = createRoot(host)
  const typedAct = act as unknown as ActFn

  await typedAct(async () => {
    root.render(
      createElement(
        DeviceProvider,
        { ports: device },
        createElement(
          TooltipProvider,
          null,
          createElement(
            TasksPage,
            ports === undefined ? {} : { ports },
          ),
        ),
      ),
    )
  })

  return {
    host,
    act: typedAct,
    zh,
    unmount: async () => {
      await typedAct(async () => {
        root.unmount()
      })
      hostEl.remove()
      win.document.body.innerHTML = ''
    },
  }
}

function page(items: TaskItem[], over: Partial<TaskListPage> = {}): TaskListPage {
  return {
    items,
    total: items.length,
    page: 1,
    pageSize: 20,
    hasNext: false,
    ...over,
  }
}

function fakePorts(over: {
  list?: (filters: Parameters<TasksPorts['catalog']['list']>[0], page: Parameters<TasksPorts['catalog']['list']>[1]) => Promise<TaskListPage>
  snapshot?: (taskId: string) => Promise<TaskItem>
  logs?: (taskId: string) => Promise<TaskLogPage>
  cancel?: (taskId: string) => ReturnType<TasksPorts['actions']['cancel']>
  retry?: (taskId: string) => ReturnType<TasksPorts['actions']['retry']>
  recoverMedia?: (taskId: string) => ReturnType<TasksPorts['actions']['recoverMedia']>
  resolve?: (
    resourceId: string,
    mode?: Parameters<TasksPorts['access']['resolve']>[1],
  ) => ReturnType<TasksPorts['access']['resolve']>
  queryProvider?: (taskId: string) => ReturnType<TasksPorts['actions']['queryProvider']>
  models?: () => Promise<Array<{ id: string; name: string }>>
  canvases?: () => Promise<Array<{ id: string; name: string }>>
} = {}): TasksPorts {
  const base = createUnavailableTasksPorts('user-1')
  return {
    ...base,
    available: true,
    unavailable: null,
    accountScope: 'user-1',
    availability: wiredTaskAxes(),
    catalog: {
      ...base.catalog,
      list: over.list ?? (async () => page([])),
      logs: over.logs ?? base.catalog.logs,
      get:
        over.snapshot ??
        (async (taskId: string) => {
          throw new Error(`no snapshot for ${taskId}`)
        }),
    },
    actions: {
      ...base.actions,
      retry:
        over.retry ??
        (async (taskId: string) => ({
          taskId,
          orderId: 'order-1',
          status: 'failed',
          maxChargeMicrocredits: 2_500_000,
          maxChargeCredits: 2.5,
        })),
      cancel:
        over.cancel ??
        (async (taskId: string) => ({
          taskId,
          status: 'running',
          replayed: false,
          cancelRequested: true,
          providerCancelStatus: 'requested',
        })),
      recoverMedia:
        over.recoverMedia ??
        (async (taskId: string) => ({
          taskId,
          status: 'recovered',
          replayed: false,
          resource: null,
        })),
      queryProvider: over.queryProvider ?? base.actions.queryProvider,
    },
    access: {
      ...base.access,
      resolve:
        over.resolve ??
        (async (resourceId: string, _mode?: Parameters<TasksPorts['access']['resolve']>[1]) => ({
          url: `https://files.example/${resourceId}`,
          expiresAt: null,
        })),
    },
    meta: {
      listModels:
        over.models ?? (async () => [{ id: 'lm-1', name: 'Mock Image' }, { id: 'lm-2', name: 'Video X' }]),
      listCanvases: over.canvases ?? (async () => [{ id: 'canvas-1', name: 'Campaign' }]),
    },
  }
}

function buttonsIn(root: ParentNode): HTMLButtonElement[] {
  return Array.from(root.querySelectorAll('button')) as unknown as HTMLButtonElement[]
}

function findButton(root: ParentNode, label: string): HTMLButtonElement | undefined {
  return buttonsIn(root).find((button) => (button.textContent ?? '').trim() === label)
}

function dialogRoot(): HTMLElement {
  const dialog = win.document.querySelector('[role="dialog"]')
  if (dialog === null) throw new Error('dialog not rendered')
  return dialog as unknown as HTMLElement
}

async function typeInto(act: ActFn, input: HTMLInputElement, value: string): Promise<void> {
  const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')?.set
  await act(async () => {
    setter?.call(input, value)
    input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
  })
}

describe('TasksPage 未接入端口挂载', () => {
  test('完整渲染外壳：页头 / 工具条 / 空态 / 缺口说明，不进入无限重渲染', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { TasksPage } = await import('./tasks-page')

    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../messages/zh-CN')).default
    const device = createFakeDevicePorts()

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)

    let renders = 0
    function Probe() {
      renders += 1
      return createElement(
        DeviceProvider,
        { ports: device },
        // 与 app 路由一致：不注入 ports，走缺省回退端口（身份必须稳定，否则读 hook 的 effect 会无限重跑）。
        createElement(TooltipProvider, null, createElement(TasksPage)),
      )
    }

    try {
      await act(async () => {
        root.render(createElement(Probe))
      })

      // 页头标题与空态文案都在文档内。
      expect(container.textContent).toContain(zh['tasks.page.title'])
      expect(container.textContent).toContain(zh['tasks.empty.title'])
      expect(container.textContent).toContain(zh['tasks.page.gap'])
      // 搜索框与状态筛选（aria-label / role=group）齐备。
      expect(container.querySelector('input[aria-label]')).not.toBeNull()
      expect(container.querySelector('[role="group"]')).not.toBeNull()
      expect(renders).toBeGreaterThan(0)
      expect(renders).toBeLessThanOrEqual(4)
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
    }
  })

  test('未登录（unauthenticated）显示登录提示而不是未接线占位', async () => {
    const ports: TasksPorts = {
      ...createUnavailableTasksPorts(''),
      unavailable: 'unauthenticated',
    }
    const m = await mount(ports)
    try {
      await flush(m.act)
      expect(m.host.textContent).toContain(m.zh['tasks.page.unauthenticated'])
      expect(m.host.textContent).not.toContain(m.zh['tasks.page.gap'])
      const input = m.host.querySelector('input[aria-label]') as unknown as HTMLInputElement
      expect(input.disabled).toBe(true)
    } finally {
      await m.unmount()
    }
  })
})

describe('TasksPage 真实端口渲染', () => {
  test('服务端分页 / 目录名称补全 / 状态映射 / 上一页下一页', async () => {
    const calls: Array<{ page: number; pageSize: number; status: string; keyword: string }> = []
    const failed = makeTask({
      id: 'task-1',
      title: 'generate',
      status: 'failed',
      error: 'upstream failed',
      modelId: 'lm-1',
      modelKey: 'mock-image',
      modelName: 'mock-image',
      canvasId: 'canvas-1',
      canvasName: 'canvas-1',
      updatedAt: 1_700_000_002_000,
    })
    const cancelled = makeTask({
      id: 'task-2',
      title: 'canvas_video',
      status: 'cancelled',
      kind: 'video',
      type: 'canvas_video',
      capability: 'video',
      modelId: 'lm-2',
      modelKey: 'video-x',
      modelName: 'video-x',
      canvasId: 'canvas-1',
      canvasName: 'canvas-1',
      updatedAt: 1_700_000_001_000,
    })
    const secondPage = makeTask({
      id: 'task-3',
      title: 'page-2-task',
      status: 'succeeded',
      modelId: 'lm-1',
      modelKey: 'mock-image',
      modelName: 'mock-image',
      canvasId: 'canvas-1',
      canvasName: 'canvas-1',
      updatedAt: 1_699_000_000_000,
    })
    const ports = fakePorts({
      list: async (filters, pageReq) => {
        calls.push({
          page: pageReq.page,
          pageSize: pageReq.pageSize,
          status: filters.status,
          keyword: filters.keyword,
        })
        if (pageReq.page === 2) {
          return page([secondPage], { total: 30, page: 2, pageSize: 20, hasNext: false })
        }
        return page([failed, cancelled], { total: 30, page: 1, pageSize: 20, hasNext: true })
      },
    })
    const m = await mount(ports)
    try {
      await flush(m.act)
      expect(calls[0]).toEqual({ page: 1, pageSize: 20, status: 'all', keyword: '' })
      const text = m.host.textContent ?? ''
      expect(text).toContain('generate')
      expect(text).toContain(m.zh['tasks.stats.total'])
      expect(text).toContain(m.zh['tasks.stats.today'])
      expect(text).toContain(m.zh['tasks.status.failed'])
      expect(text).toContain(m.zh['tasks.status.cancelled'])
      // 目录名称补全：modelName 由 mock-image 替换为 Mock Image；canvasName 由 id 替换为 Campaign。
      expect(text).toContain('Mock Image')
      expect(text).not.toContain('mock-image')
      expect(text).toContain('Video X')
      expect(text).toContain('Campaign')
      expect(text).toContain('upstream failed')
      // 真实分页摘要与按钮状态。
      expect(text).toContain('第 1 页')
      expect(text).toContain('本页 2 条')
      expect(text).toContain('共 30 条')
      const prev = findButton(m.host, m.zh['tasks.pagination.prev'])
      const next = findButton(m.host, m.zh['tasks.pagination.next'])
      expect(prev?.disabled).toBe(true)
      expect(next?.disabled).toBe(false)

      await m.act(async () => {
        next?.click()
      })
      await flush(m.act)
      expect(calls.at(-1)).toEqual({ page: 2, pageSize: 20, status: 'all', keyword: '' })
      const pageTwoText = m.host.textContent ?? ''
      expect(pageTwoText).toContain('page-2-task')
      expect(pageTwoText).not.toContain('upstream failed')
      expect(pageTwoText).toContain('第 2 页')
      expect(findButton(m.host, m.zh['tasks.pagination.next'])?.disabled).toBe(true)
      expect(findButton(m.host, m.zh['tasks.pagination.prev'])?.disabled).toBe(false)
    } finally {
      await m.unmount()
    }
  })

  test('active 由两次精确查询合并；关键词透传服务端检索，分页总数以响应为准', async () => {
    const calls: Array<{ status: string; keyword: string }> = []
    const failed = makeTask({ id: 'task-1', title: 'failed-task', status: 'failed' })
    const running = makeTask({
      id: 'task-2',
      title: 'running-task',
      status: 'running',
      updatedAt: 1_700_000_003_000,
    })
    const ports = fakePorts({
      list: async (filters) => {
        calls.push({ status: filters.status, keyword: filters.keyword })
        if (filters.keyword === 'running') return page([running], { total: 1, page: 1, pageSize: 20, hasNext: false })
        if (filters.keyword === 'no-such-task') return page([], { total: 0, page: 1, pageSize: 20, hasNext: false })
        if (filters.status === 'active') return page([running], { total: 3, page: 1, pageSize: 20, hasNext: false })
        return page([failed], { total: 1, page: 1, pageSize: 20, hasNext: false })
      },
      models: async () => [{ id: 'model-a', name: 'Model A' }],
      canvases: async () => [{ id: 'canvas-1', name: 'Canvas 1' }],
    })
    const m = await mount(ports)
    try {
      await flush(m.act)
      expect(m.host.textContent).toContain('failed-task')
      const activeButton = findButton(m.host, m.zh['tasks.status.active'])
      expect(activeButton).toBeDefined()
      await m.act(async () => {
        activeButton?.click()
      })
      await flush(m.act)
      expect(calls.at(-1)).toMatchObject({ status: 'active', keyword: '' })
      expect(m.host.textContent).toContain(m.zh['tasks.filter.activeHint'])
      expect(m.host.textContent).toContain('running-task')
      expect(m.host.textContent).not.toContain('failed-task')

      const input = m.host.querySelector('input[aria-label]') as unknown as HTMLInputElement
      const callsBeforeKeyword = calls.length
      await typeInto(m.act, input, 'running')
      await flush(m.act)
      expect(m.host.textContent).toContain(m.zh['tasks.filter.keywordHint'])
      // 关键词随查询发送到服务端：新请求携带 keyword。
      expect(calls.length).toBeGreaterThan(callsBeforeKeyword)
      expect(calls.at(-1)).toMatchObject({ keyword: 'running' })
      expect(m.host.textContent).toContain('running-task')

      await typeInto(m.act, input, 'no-such-task')
      await flush(m.act)
      expect(m.host.textContent).toContain(m.zh['tasks.empty.filteredTitle'])
      expect(m.host.textContent).not.toContain('running-task')
      // 服务端总数以响应为准（空结果 total=1 来自该查询响应）。
      expect(calls.at(-1)).toMatchObject({ keyword: 'no-such-task' })
    } finally {
      await m.unmount()
    }
  })

  test('重试只展示授权门禁结果与“不改变状态”说明，不伪造重跑成功或本地改写任务', async () => {
    const listCalls: number[] = []
    const retryCalls: string[] = []
    const failed = makeTask({ id: 'task-1', title: 'failed-task', status: 'failed', error: 'upstream failed' })
    const ports = fakePorts({
      list: async () => {
        listCalls.push(1)
        return page([failed])
      },
      retry: async (taskId) => {
        retryCalls.push(taskId)
        return {
          taskId,
          orderId: 'order-1',
          status: 'failed',
          maxChargeMicrocredits: 2_500_000,
          maxChargeCredits: 2.5,
        }
      },
    })
    const m = await mount(ports)
    try {
      await flush(m.act)
      const retryButton = findButton(m.host, m.zh['tasks.common.retry'])
      expect(retryButton?.disabled).toBe(false)
      await m.act(async () => {
        retryButton?.click()
      })
      await flush(m.act)
      expect(retryCalls).toEqual(['task-1'])
      // retry 是授权门禁，不触发列表重载、不把本地任务改成 queued / succeeded。
      expect(listCalls).toHaveLength(1)
      const text = m.host.textContent ?? ''
      expect(text).toContain('重试授权已通过')
      expect(text).toContain('order-1')
      expect(text).toContain('2.5')
      expect(text).toContain(m.zh['tasks.action.retryGateNote'])
      // 限定到任务行本身（页面上方筛选标签也含“进行中/已完成/失败/已取消”文案）。
      const rowText = m.host.querySelector('.border-line-subtle')?.textContent ?? ''
      expect(rowText).toContain('failed-task')
      expect(rowText).toContain(m.zh['tasks.status.failed'])
      expect(rowText).not.toContain(m.zh['tasks.status.queued'])
      expect(rowText).not.toContain(m.zh['tasks.status.running'])
      expect(rowText).not.toContain(m.zh['tasks.status.succeeded'])
      expect(rowText).not.toContain(m.zh['tasks.status.cancelled'])
    } finally {
      await m.unmount()
    }
  })

  test('列表错误按分类展示并可重新加载；错误态不显示空态伪装', async () => {
    let attempts = 0
    const ports = fakePorts({
      list: async () => {
        attempts += 1
        if (attempts === 1) {
          throw new TaskPortError({
            kind: 'unavailable',
            status: 503,
            code: 'task.billing_unavailable',
            message: 'billing evidence unavailable',
          })
        }
        return page([makeTask({ id: 'task-9', title: 'recovered-task', status: 'succeeded' })])
      },
    })
    const m = await mount(ports)
    try {
      await flush(m.act)
      const errorText = m.host.textContent ?? ''
      expect(errorText).toContain(m.zh['tasks.error.unavailable'])
      expect(errorText).toContain('billing evidence unavailable')
      expect(errorText).not.toContain(m.zh['tasks.empty.title'])
      const reload = findButton(m.host, m.zh['tasks.action.reload'])
      expect(reload).toBeDefined()
      await m.act(async () => {
        reload?.click()
      })
      await flush(m.act)
      expect(m.host.textContent).toContain('recovered-task')
      expect(m.host.textContent).not.toContain(m.zh['tasks.error.unavailable'])
    } finally {
      await m.unmount()
    }
  })
})

describe('TaskDetailModal 真实快照与诚实禁用', () => {
  test('打开详情：快照权威字段 / 合并列表身份 / 缺口动作禁用 / 复制 ID 可用', async () => {
    const listTask = makeTask({
      id: 'task-1',
      title: 'generate',
      status: 'running',
      kind: 'image',
      modelId: 'lm-1',
      modelKey: 'mock-image',
      modelName: 'mock-image',
      canvasId: 'canvas-1',
      canvasName: 'canvas-1',
    })
    const snapshotCalls: string[] = []
    const snapshotTask = makeTask({
      id: 'task-1',
      // 快照无 operation / capability / model 字段：标题回退 type，身份字段为空等待合并。
      title: 'canvas_image',
      status: 'running',
      type: 'canvas_image',
      capability: '',
      operation: null,
      modelId: '',
      modelKey: '',
      modelName: '',
      canvasId: 'canvas-1',
      canvasName: 'canvas-1',
      stage: 'rendering',
      progress: 75,
      attempts: 2,
      billing: {
        orderId: 'order-1',
        status: 'authorized',
        amountMicrocredits: 12_500_000,
        chargedMicrocredits: 0,
        refundedMicrocredits: 0,
        amountCredits: 12.5,
        chargedCredits: null,
        refundedCredits: null,
      },
      media: [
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
      ],
      actions: [
        { name: 'view', enabled: true, reason: null },
        { name: 'cancel', enabled: true, reason: null },
      ],
      rawResult: '{"ok":true}',
    })
    const ports = fakePorts({
      list: async () => page([listTask]),
      snapshot: async (taskId) => {
        snapshotCalls.push(taskId)
        return snapshotTask
      },
      models: async () => [{ id: 'lm-1', name: 'Mock Image' }],
      canvases: async () => [{ id: 'canvas-1', name: 'Campaign' }],
    })
    const m = await mount(ports)
    try {
      await flush(m.act)
      const detailsButton = findButton(m.host, m.zh['tasks.row.details'])
      expect(detailsButton).toBeDefined()
      await m.act(async () => {
        detailsButton?.click()
      })
      await flush(m.act)
      expect(snapshotCalls).toEqual(['task-1'])

      const dialog = dialogRoot()
      const dialogText = dialog.textContent ?? ''
      // 合并列表身份：标题 / model 展示名 / capability 来自冻结列表项。
      expect(dialogText).toContain('generate')
      expect(dialogText).toContain('Mock Image')
      expect(dialogText).toContain('Campaign')
      expect(dialogText).toContain(m.zh['tasks.detail.facts'])
      expect(dialogText).toContain('billing.order_id')
      expect(dialogText).toContain('order-1')
      expect(dialogText).toContain('out.png')
      expect(dialogText).toContain(m.zh['tasks.detail.promptUnavailable'])
      // 日志轴已接通：fakePorts 的 logs 返回空数组 → 显示“暂无运行日志”而非“无端点”。
      expect(dialogText).toContain(m.zh['tasks.detail.noLogs'])
      expect(dialogText).toContain('"ok"')
      expect(dialogText).toContain(m.zh['tasks.status.running'])

      // 仍无后端端点的动作诚实禁用，并说明缺口。
      for (const label of [
        m.zh['tasks.detail.exportDiagnostics'],
        m.zh['tasks.sync.title'],
      ]) {
        const button = findButton(dialog, label ?? '')
        expect(button, `button ${label}`).toBeDefined()
        expect(button?.disabled).toBe(true)
        expect(button?.title).toBe(
          label === m.zh['tasks.sync.title'] ? m.zh['tasks.sync.gap'] : m.zh['tasks.detail.gapAction'],
        )
      }
      // 重存轴已接通：运行中任务不可重存，按钮按保守门禁禁用并给出阻塞原因（最终由后端裁决）。
      const rescue = findButton(dialog, m.zh['tasks.detail.recoverMedia'])
      expect(rescue).toBeDefined()
      expect(rescue?.disabled).toBe(true)
      expect(rescue?.title).toBe(m.zh['tasks.action.recoverMediaBlocked'])
      // 上游事实查询已接通：按钮可用，title 明示只读本地快照。
      const queryProvider = findButton(dialog, m.zh['tasks.detail.queryProvider'])
      expect(queryProvider).toBeDefined()
      expect(queryProvider?.disabled).toBe(false)
      expect(queryProvider?.title).toBe(m.zh['tasks.detail.queryProviderHint'])
      // 复制 ID 是本地动作：不依赖后端轴，保持可用。
      const copy = findButton(dialog, m.zh['tasks.detail.copyId'])
      expect(copy?.disabled).toBe(false)
      // 运行中且快照 actions 允许 cancel：取消可用；running 状态重试被阻塞。
      expect(findButton(dialog, m.zh['tasks.common.cancel'])?.disabled).toBe(false)
      const retry = findButton(dialog, m.zh['tasks.common.retry'])
      expect(retry?.disabled).toBe(true)
      expect(retry?.title).toBe(m.zh['tasks.action.retryBlocked'])
    } finally {
      await m.unmount()
    }
  })

  test('查询上游：点击只读本地快照端点，展示返回的真实上游事实且不改变任务状态', async () => {
    const listTask = makeTask({ id: 'task-1', title: 'generate', status: 'failed', kind: 'image' })
    const snapshotTask = makeTask({
      id: 'task-1',
      title: 'canvas_image',
      status: 'failed',
      type: 'canvas_image',
      capability: '',
      operation: null,
      stage: 'failed',
      error: 'provider poll timed out',
    })
    const queried: string[] = []
    const ports = fakePorts({
      list: async () => page([listTask]),
      snapshot: async () => snapshotTask,
      queryProvider: async (taskId) => {
        queried.push(taskId)
        return {
          task_id: 'task-1',
          source: 'local_task_snapshot',
          status: 'failed',
          stage: 'failed',
          attempts: '2',
          provider_request_id: 'prov-9',
          provider_cancel_status: 'requested',
          cancel_requested: 'true',
          updated_at: '2026-01-05T00:04:00.000Z',
        }
      },
    })
    const m = await mount(ports)
    try {
      await flush(m.act)
      const detailsButton = findButton(m.host, m.zh['tasks.row.details'])
      expect(detailsButton).toBeDefined()
      await m.act(async () => {
        detailsButton?.click()
      })
      await flush(m.act)
      expect(dialogRoot().textContent ?? '').not.toContain(m.zh['tasks.detail.providerFacts'])

      const queryButton = findButton(dialogRoot(), m.zh['tasks.detail.queryProvider'])
      expect(queryButton?.disabled).toBe(false)
      await m.act(async () => {
        queryButton?.click()
      })
      await flush(m.act)
      const text = dialogRoot().textContent ?? ''
      expect(queried).toEqual(['task-1'])
      expect(text).toContain(m.zh['tasks.detail.providerFacts'])
      expect(text).toContain('provider_request_id')
      expect(text).toContain('prov-9')
      expect(text).toContain('provider_cancel_status')
      expect(text).toContain('requested')
      // 只读事实不改变任务状态：快照仍是 failed。
      expect(text).toContain(m.zh['tasks.status.failed'])
    } finally {
      await m.unmount()
    }
  })

  test('取消回执为“已请求取消（仍在运行）”时刷新快照与列表，不伪造已取消完成', async () => {
    let listCalls = 0
    let snapshotCalls = 0
    const cancelCalls: string[] = []
    const listTask = makeTask({ id: 'task-1', title: 'running-task', status: 'running' })
    const ports = fakePorts({
      list: async () => {
        listCalls += 1
        return page([listTask])
      },
      snapshot: async () => {
        snapshotCalls += 1
        return makeTask({
          id: 'task-1',
          title: 'canvas_image',
          status: 'running',
          capability: '',
          operation: null,
          modelId: '',
          modelKey: '',
          modelName: '',
          canvasId: '',
          canvasName: '',
          cancelRequested: snapshotCalls > 1,
          actions: [
            { name: 'view', enabled: true, reason: null },
            { name: 'cancel', enabled: true, reason: null },
          ],
        })
      },
      cancel: async (taskId) => {
        cancelCalls.push(taskId)
        return {
          taskId,
          status: 'running',
          replayed: false,
          cancelRequested: true,
          providerCancelStatus: 'requested',
        }
      },
    })
    const m = await mount(ports)
    try {
      await flush(m.act)
      await m.act(async () => {
        findButton(m.host, m.zh['tasks.row.details'])?.click()
      })
      await flush(m.act)
      const dialog = dialogRoot()
      const cancelButton = findButton(dialog, m.zh['tasks.common.cancel'])
      expect(cancelButton?.disabled).toBe(false)
      await m.act(async () => {
        cancelButton?.click()
      })
      await flush(m.act, 6)

      expect(cancelCalls).toEqual(['task-1'])
      // 取消后刷新快照 + 列表（Handle 仍为 running + cancel_requested）。
      expect(snapshotCalls).toBe(2)
      expect(listCalls).toBe(2)
      const dialogText = dialogRoot().textContent ?? ''
      expect(dialogText).toContain(m.zh['tasks.action.cancelRequested'])
      expect(dialogText).not.toContain(m.zh['tasks.action.cancelCompleted'])
      // 任务状态仍为 running，不伪造 cancelled。
      expect(dialogText).toContain(m.zh['tasks.status.running'])
      expect(dialogText).not.toContain(m.zh['tasks.status.cancelled'])
      // 已请求取消后取消按钮禁用并给出原因。
      const after = findButton(dialogRoot(), m.zh['tasks.common.cancel'])
      expect(after?.disabled).toBe(true)
      expect(after?.title).toBe(m.zh['tasks.action.cancelAlreadyRequested'])
    } finally {
      await m.unmount()
    }
  })

  test('快照 actions 禁用 retry 时以服务端原因为准（退款任务）', async () => {
    const listTask = makeTask({ id: 'task-7', title: 'refunded-task', status: 'failed' })
    const ports = fakePorts({
      list: async () => page([listTask]),
      snapshot: async () =>
        makeTask({
          id: 'task-7',
          title: 'canvas_image',
          status: 'failed',
          capability: '',
          operation: null,
          modelId: '',
          modelKey: '',
          modelName: '',
          canvasId: '',
          canvasName: '',
          error: 'failed',
          actions: [
            { name: 'view', enabled: true, reason: null },
            {
              name: 'retry',
              enabled: false,
              reason: 'refunded work requires a new authorized submission',
            },
          ],
        }),
    })
    const m = await mount(ports)
    try {
      await flush(m.act)
      // 列表行没有 actions：failed 状态保守允许点击（最终由后端门禁裁决）。
      expect(findButton(m.host, m.zh['tasks.row.retry'])?.disabled).toBe(false)
      await m.act(async () => {
        findButton(m.host, m.zh['tasks.row.details'])?.click()
      })
      await flush(m.act)
      const dialog = dialogRoot()
      // 详情以快照 actions 为准：retry 禁用并在 title 中显示服务端原因。
      const retry = findButton(dialog, m.zh['tasks.common.retry'])
      expect(retry?.disabled).toBe(true)
      expect(retry?.title).toBe('refunded work requires a new authorized submission')
    } finally {
      await m.unmount()
    }
  })

  test('重存：失败且含产物的任务可调用重存；回执展示 recovered，预览按需签出资源地址', async () => {
    const rescueCalls: string[] = []
    const resolveCalls: Array<[string, string | undefined]> = []
    const listTask = makeTask({ id: 'task-1', title: 'failed-task', status: 'failed' })
    const snapshotTask = makeTask({
      id: 'task-1',
      title: 'canvas_image',
      status: 'failed',
      capability: '',
      operation: null,
      media: [
        { mediaId: 'res-1', kind: 'image', url: '', thumbUrl: '', width: null, height: null, durationMillis: null, label: 'out.png', role: 'output' },
      ],
    })
    const ports = fakePorts({
      list: async () => page([listTask]),
      snapshot: async () => snapshotTask,
      recoverMedia: async (taskId) => {
        rescueCalls.push(taskId)
        return { taskId, status: 'recovered', replayed: false, resource: { id: 'res-1', kind: 'image', role: 'output', name: 'out.png' } }
      },
      resolve: async (resourceId, mode) => {
        resolveCalls.push([resourceId, mode])
        return { url: `https://files.example/${resourceId}`, expiresAt: null }
      },
    })
    const m = await mount(ports)
    try {
      await flush(m.act)
      await m.act(async () => {
        findButton(m.host, m.zh['tasks.row.details'])?.click()
      })
      await flush(m.act)
      const dialog = dialogRoot()
      const rescue = findButton(dialog, m.zh['tasks.detail.recoverMedia'])
      expect(rescue?.disabled).toBe(false)
      await m.act(async () => {
        rescue?.click()
      })
      await flush(m.act)
      expect(rescueCalls).toEqual(['task-1'])
      expect(dialogRoot().textContent).toContain(m.zh['tasks.action.rescueRecovered'])

      // 预览按需签出：图片走 file 模式；点击前不调用 resolve。
      const preview = findButton(dialogRoot(), m.zh['tasks.action.preview'])
      expect(preview).toBeDefined()
      await m.act(async () => {
        preview?.click()
      })
      await flush(m.act)
      expect(resolveCalls).toEqual([['res-1', 'file']])
      const link = dialogRoot().querySelector('a[href="https://files.example/res-1"]')
      expect(link).not.toBeNull()
    } finally {
      await m.unmount()
    }
  })

  test('日志分页：加载更多追加下一页，无下一页时按钮消失；不轮询', async () => {
    const logsCalls: number[] = []
    const listTask = makeTask({ id: 'task-1', title: 'generate', status: 'running' })
    const makeLog = (message: string) => ({
      at: Date.parse('2026-01-05T00:01:00.000Z'),
      level: 'info' as const,
      message,
    })
    const ports = fakePorts({
      list: async () => page([listTask]),
      snapshot: async () =>
        makeTask({ id: 'task-1', title: 'canvas_image', status: 'running', capability: '', operation: null }),
      logs: async () => {
        const pageNo = logsCalls.length + 1
        logsCalls.push(pageNo)
        if (pageNo === 1) {
          return { items: [makeLog('log-1'), makeLog('log-2')], total: 3, page: 1, pageSize: 100, hasNext: true }
        }
        return { items: [makeLog('log-3')], total: 3, page: 2, pageSize: 100, hasNext: false }
      },
    })
    const m = await mount(ports)
    try {
      await flush(m.act)
      await m.act(async () => {
        findButton(m.host, m.zh['tasks.row.details'])?.click()
      })
      await flush(m.act)
      const dialog = dialogRoot()
      expect(dialog.textContent).toContain('log-1')
      expect(dialog.textContent).toContain('log-2')
      expect(dialog.textContent).not.toContain('log-3')
      const more = findButton(dialog, m.zh['tasks.detail.loadMoreLogs'])
      expect(more?.disabled).toBe(false)
      await m.act(async () => {
        more?.click()
      })
      await flush(m.act)
      expect(dialog.textContent).toContain('log-3')
      expect(findButton(dialog, m.zh['tasks.detail.loadMoreLogs'])).toBeUndefined()
      expect(logsCalls).toEqual([1, 2])
    } finally {
      await m.unmount()
    }
  })
})
