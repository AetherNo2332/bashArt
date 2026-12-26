import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type {
  AdminRow,
  AnalyticsLogQuery,
  CallLogRecoveryDraft,
  CallLogUpstreamTaskDraft,
  CallLogUpstreamTaskOutcome,
  CallLogUrlRecoveryDraft,
} from '../../model/types'

/**
 * 调用日志页挂载回归（经 AdminPage → AdminShell → useAdminConfigData → LogsPane）：
 * - 初始查询默认第一页 / 20 条，筛选为空；
 * - 状态 / 模型 / 用户 / 关键词 / 时间范围与分页都进入真实查询并触发重读统计；
 * - 导出透传当前筛选；重置回到初始查询。
 */

const win = new Window({ url: 'http://localhost:5274/admin/logs' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLInputElement = win.HTMLInputElement
scope.SVGElement = win.SVGElement
scope.DocumentFragment = win.DocumentFragment
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
// Radix 内部经 EventTarget.prototype 取原生监听；happy-dom 元素不在 bun EventTarget 原型链上，
// 把全局 EventTarget 对齐到 happy-dom，避免 Select 弹层 aria-hidden 注册监听时报 ERR_INVALID_THIS。
scope.EventTarget = win.EventTarget
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

class StubMutationObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.MutationObserver = (win.MutationObserver ?? StubMutationObserver) as unknown as typeof MutationObserver

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
})

let _act: typeof import('react')['act']
let _createElement: typeof import('react')['createElement']
let _createRoot: typeof import('react-dom/client')['createRoot']
let MemoryRouter: typeof import('react-router-dom')['MemoryRouter']
let DeviceProvider: typeof import('@/shared/device/device-context')['DeviceProvider']
let createFakeDevicePorts: typeof import('@/foundation/device')['createFakeDevicePorts']
let createUnavailableAdminPorts: typeof import('../../api/unavailable-ports')['createUnavailableAdminPorts']
let AdminPage: typeof import('../admin-page')['AdminPage']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ MemoryRouter } = await import('react-router-dom'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ AdminPage } = await import('../admin-page'))
})

const ROWS: AdminRow[] = Array.from({ length: 20 }, (_, index) => ({
  id: `log-${index + 1}`,
  time: '2026-12-19T10:00:00Z',
  model: 'gpt-image',
  user: 'u1',
  channel: 'ch-1',
  kind: 'generate',
  status: 'succeeded',
  taskId: 'task-1',
  taskStatus: 'succeeded',
  capability: 'image',
  traceId: index === 0 ? 'trace-1' : null,
  requestId: index === 0 ? 'req-1' : null,
  mediaResourceId: 'media-1',
  mediaKind: index === 0 ? 'image' : '',
  mediaName: index === 0 ? 'poster.png' : '',
  ...(index === 0 ? { userDisplayName: '展示名甲', channelName: '渠道名甲' } : {}),
}))

async function mount(
  options: {
    mediaBlob?: Blob | null
    queryOutcome?: CallLogUpstreamTaskOutcome
    detail?: Partial<AdminRow>
  } = {},
) {
  const listQueries: AnalyticsLogQuery[] = []
  const statsQueries: AnalyticsLogQuery[] = []
  const exportQueries: AnalyticsLogQuery[] = []
  const mediaCalls: string[] = []
  const urlCalls: CallLogUrlRecoveryDraft[] = []
  const queryCalls: CallLogUpstreamTaskDraft[] = []
  const queryBatchCalls: CallLogUpstreamTaskDraft[][] = []
  const recoverMediaCalls: CallLogRecoveryDraft[] = []
  const batchRecoverCalls: CallLogRecoveryDraft[][] = []
  let detailCalls = 0
  const mediaBlob =
    options.mediaBlob === undefined
      ? new Blob(['media'], { type: 'image/png' })
      : options.mediaBlob
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    listAnalyticsLogs: async (query) => {
      listQueries.push(query)
      const page = query.page
      const rows = page === 1 ? ROWS : ROWS.slice(0, 5)
      return { rows, total: 45, page }
    },
    getCallLogStats: async (query) => {
      statsQueries.push(query)
      return { total: 45, succeeded: 40, failed: 5, avgLatencyMs: 123 }
    },
    getCallLogDetail: async (id) => {
      detailCalls++
      return { ...ROWS[0], id, ...(options.detail ?? {}) }
    },
    listChannels: async () => ({ rows: [{ id: 'ch-1', name: 'Channel 1' }], total: 1, page: 1 }),
    exportCallLogsCsv: async (query) => {
      exportQueries.push(query)
      return new Blob(['id\nlog-1'], { type: 'text/csv' })
    },
    readCallLogMedia: async (id) => {
      mediaCalls.push(id)
      return mediaBlob
    },
    recoverCallLogMedia: async (draft) => {
      recoverMediaCalls.push(draft)
      return {
        logId: draft.logId,
        taskId: 'task-1',
        orderId: undefined,
        status: 'restored',
        replayed: false,
      }
    },
    recoverCallLogMediaBatch: async (drafts) => {
      batchRecoverCalls.push(drafts)
      return {
        items: drafts.map((draft) => ({
          logId: draft.logId,
          taskId: 'task-1',
          orderId: undefined,
          status: 'restored',
          replayed: false,
        })),
      }
    },
    recoverCallLogUrl: async (draft) => {
      urlCalls.push(draft)
      return { logId: draft.logId, taskId: 'task-1', orderId: undefined, status: 'replayed', replayed: true }
    },
    queryCallLogUpstreamTask: async (draft) => {
      queryCalls.push(draft)
      return (
        options.queryOutcome ?? {
          ok: true,
          task: {
            taskId: 'task-1',
            orderId: 'order-1',
            providerRequestId: 'p1',
            status: 'succeeded',
            providerStatus: 'succeeded',
            recovered: true,
            replayed: false,
            resource: { id: 'asset-1', kind: 'image', role: 'poster', name: 'poster.png' },
          },
        }
      )
    },
    queryCallLogUpstreamTaskBatch: async (drafts) => {
      queryBatchCalls.push(drafts)
      return {
        items: [
          {
            logId: 'log-1',
            taskId: 'task-1',
            task: {
              status: 'succeeded',
              providerStatus: 'succeeded',
              recovered: true,
              resource: { id: 'asset-1', kind: 'image', role: 'poster', name: 'poster.png' },
            },
          },
          { logId: 'log-2', error: 'call_log_no_task' },
          { logId: 'log-3', error: 'recovery_conflict' },
          { logId: 'log-4', error: 'invalid_request' },
          { logId: 'log-5', error: 'task_recovery_failed' },
          { logId: 'log-6', error: 'some_unknown_code' },
        ],
      }
    },
  }
  const device = createFakeDevicePorts()
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(
    DeviceProvider,
    { ports: device },
    _createElement(MemoryRouter, { initialEntries: ['/admin/logs'] }, _createElement(AdminPage, { ports })),
  )
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => undefined)

  const click = async (target: unknown) => {
    await _act(async () => {
      ;(target as HTMLElement).dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
  }
  const setInputValue = async (input: HTMLElement, value: string) => {
    const proto =
      input instanceof win.HTMLTextAreaElement
        ? win.HTMLTextAreaElement.prototype
        : win.HTMLInputElement.prototype
    const setter = Object.getOwnPropertyDescriptor(proto, 'value')!.set!
    await _act(async () => {
      setter.call(input, value)
      input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }
  const buttonByText = (text: string) =>
    Array.from(win.document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === text,
    ) as HTMLButtonElement | undefined
  const inputByLabel = (label: string) =>
    win.document.querySelector(`input[aria-label="${label}"]`) as HTMLInputElement | null
  const textareaByLabel = (label: string) =>
    win.document.querySelector(`textarea[aria-label="${label}"]`) as HTMLTextAreaElement | null
  /** 按可见标签文本定位表单内文本输入（幂等键输入无 aria-label）。 */
  const labeledInput = (label: string) =>
    Array.from(win.document.querySelectorAll('label'))
      .find((labelEl) => labelEl.textContent?.includes(label))
      ?.querySelector('input') as HTMLInputElement | null
  /** 按可见标签文本定位表单内多行输入（原因框部分弹窗无 aria-label）。 */
  const labeledTextarea = (label: string) =>
    Array.from(win.document.querySelectorAll('label'))
      .find((labelEl) => labelEl.textContent?.includes(label))
      ?.querySelector('textarea') as HTMLTextAreaElement | null

  const optionByText = (label: string, optionText: string) =>
    Array.from(win.document.querySelectorAll('[role="option"]')).find(
      (option) => option.textContent?.trim() === optionText,
    ) as HTMLElement | undefined

  const selectOption = async (label: string, optionText: string) => {
    const trigger = win.document.querySelector(`button[aria-label="${label}"]`) as unknown as HTMLButtonElement
    if (!trigger) throw new Error(`trigger ${label} not found`)
    await click(trigger)
    await _act(async () => undefined)
    const option = optionByText(label, optionText)
    if (!option) throw new Error(`option ${optionText} not found for ${label}`)
    await click(option)
    await _act(async () => undefined)
  }

  /** 按可见标签文本定位 Select 触发器（决策选择器部分弹窗无 aria-label）。 */
  const labeledSelectOption = async (label: string, optionText: string) => {
    const labelEl = Array.from(win.document.querySelectorAll('label')).find((el) =>
      el.textContent?.includes(label),
    )
    const trigger = labelEl?.querySelector('button') as HTMLButtonElement | undefined
    if (!trigger) throw new Error(`labeled trigger ${label} not found`)
    await click(trigger)
    await _act(async () => undefined)
    const option = optionByText(label, optionText)
    if (!option) throw new Error(`option ${optionText} not found for ${label}`)
    await click(option)
    await _act(async () => undefined)
  }

  return {
    listQueries,
    statsQueries,
    exportQueries,
    mediaCalls,
    urlCalls,
    queryCalls,
    queryBatchCalls,
    recoverMediaCalls,
    batchRecoverCalls,
    getDetailCalls: () => detailCalls,
    device,
    click,
    setInputValue,
    buttonByText,
    inputByLabel,
    labeledInput,
    labeledTextarea,
    textareaByLabel,
    selectOption,
    labeledSelectOption,
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('LogsPane：筛选、分页与导出透传', () => {
  test('初始查询为第一页 / 20 条 / 无筛选；统计与列表读同一 query', async () => {
    const view = await mount()
    try {
      expect(view.listQueries).toHaveLength(1)
      expect(view.listQueries[0]).toMatchObject({ page: 1, pageSize: 20 })
      expect(view.listQueries[0]?.status ?? null).toBeNull()
      expect(view.listQueries[0]?.model ?? null).toBeNull()
      expect(view.listQueries[0]?.user ?? null).toBeNull()
      expect(view.listQueries[0]?.keyword ?? null).toBeNull()
      expect(view.listQueries[0]?.operation ?? null).toBeNull()
      expect(view.listQueries[0]?.from ?? null).toBeNull()
      expect(view.listQueries[0]?.to ?? null).toBeNull()
      expect(view.statsQueries[0]).toEqual(view.listQueries[0])
      expect(win.document.body.textContent).toContain('第 1 / 3 页，共 45 条')
    } finally {
      await view.cleanup()
    }
  })

  test('状态 / 模型 / 用户 / 关键词 / 时间范围 + 应用筛选 + 分页全部进入真实 query', async () => {
    const view = await mount()
    try {
      const statusGroup = win.document.querySelector('[role="group"][aria-label="状态"]')!
      const statusButtons = Array.from(statusGroup.querySelectorAll('button'))
      await view.click(statusButtons.find((button) => button.textContent?.trim() === '失败'))
      await view.setInputValue(view.inputByLabel('模型')!, 'gpt-image')
      await view.setInputValue(view.inputByLabel('用户')!, 'u-42')
      await view.selectOption('渠道', 'Channel 1')
      await view.selectOption('能力', '图片')
      await view.setInputValue(view.inputByLabel('关键词')!, 'timeout')
      await view.setInputValue(view.inputByLabel('开始时间')!, '2026-12-19T00:05')
      await view.setInputValue(view.inputByLabel('结束时间')!, '2026-12-19T23:59')

      // 输入草稿期间不发起请求（仍是初次那一次）。
      expect(view.listQueries).toHaveLength(1)

      const apply = view.buttonByText('应用筛选')!
      await view.click(apply)
      await _act(async () => undefined)

      const expected = {
        page: 1,
        pageSize: 20,
        status: 'failed',
        model: 'gpt-image',
        user: 'u-42',
        channel: 'ch-1',
        capability: 'image',
        keyword: 'timeout',
        operation: null,
        from: new Date('2026-12-19T00:05').toISOString(),
        to: new Date('2026-12-19T23:59').toISOString(),
      }
      expect(view.listQueries).toHaveLength(2)
      expect(view.listQueries.at(-1)).toEqual(expected)
      // 统计请求随筛选重读，不是只按初始 query 统计。
      expect(view.statsQueries).toHaveLength(2)
      expect(view.statsQueries.at(-1)).toEqual(expected)

      // 导出透传当前筛选。
      const exportButton = view.buttonByText('导出日志 CSV')!
      await view.click(exportButton)
      await _act(async () => undefined)
      expect(view.exportQueries).toEqual([expected])

      // 分页：下一页保留全部筛选。
      const next = view.buttonByText('下一页')!
      expect(next.disabled).toBe(false)
      await view.click(next)
      await _act(async () => undefined)
      expect(view.listQueries.at(-1)).toEqual({ ...expected, page: 2 })
      expect(win.document.body.textContent).toContain('第 2 / 3 页，共 45 条')
      expect(view.buttonByText('上一页')?.disabled).toBe(false)

      // 重置：回到无筛选第一页。
      await view.click(view.buttonByText('重置'))
      await _act(async () => undefined)
      expect(view.listQueries.at(-1)).toMatchObject({ page: 1, pageSize: 20 })
      expect(view.listQueries.at(-1)?.status ?? null).toBeNull()
      expect(view.listQueries.at(-1)?.channel ?? null).toBeNull()
      expect(view.listQueries.at(-1)?.capability ?? null).toBeNull()
      expect(view.listQueries.at(-1)?.keyword ?? null).toBeNull()
      expect(view.listQueries.at(-1)?.operation ?? null).toBeNull()
      expect(view.listQueries.at(-1)?.from ?? null).toBeNull()
      expect(view.listQueries.at(-1)?.to ?? null).toBeNull()
      expect((view.inputByLabel('关键词') as HTMLInputElement).value).toBe('')
      expect((view.inputByLabel('模型') as HTMLInputElement).value).toBe('')
      expect((view.inputByLabel('操作') as HTMLInputElement).value).toBe('')
    } finally {
      await view.cleanup()
    }
  })

  test('详情媒体：预览只拉取一次并渲染图片；下载触发对象 URL；失败如实提示', async () => {
    const view = await mount()
    try {
      const firstRow = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await view.click(firstRow)
      await _act(async () => undefined)

      const preview = view.buttonByText('预览')!
      expect(preview).not.toBeUndefined()
      await view.click(preview)
      await _act(async () => undefined)

      // 预览只发一次媒体请求；图片元素进入预览对话框。
      expect(view.mediaCalls).toEqual(['log-1'])
      const img = win.document.querySelector('img[alt="poster.png"]') as HTMLImageElement | null
      expect(img).not.toBeNull()

      // 关闭预览弹窗：取消按钮在含媒体元素的 dialog 内，避免误点抽屉头部的关闭。
      const previewDialog = img!.closest('[role="dialog"]') as HTMLElement
      const cancel = Array.from(previewDialog.querySelectorAll('button')).find(
        (button) => button.textContent?.trim() === '关闭',
      )!
      await view.click(cancel)
      await _act(async () => undefined)

      // 再次预览：会话内复用缓存，不重复拉取。
      await view.click(view.buttonByText('预览')!)
      await _act(async () => undefined)
      expect(view.mediaCalls).toEqual(['log-1'])

      // 下载走设备下载轴，文件名取媒体名。
      const download = view.buttonByText('下载')!
      await view.click(download)
      await _act(async () => undefined)
      expect(view.device.downloads).toEqual([{ url: expect.any(String), filename: 'poster.png' }])
    } finally {
      await view.cleanup()
    }
  })

  test('媒体未接通：预览不渲染媒体元素，给出 warning 提示', async () => {
    const view = await mount({ mediaBlob: null })
    try {
      const firstRow = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await view.click(firstRow)
      await _act(async () => undefined)

      await view.click(view.buttonByText('预览')!)
      await _act(async () => undefined)

      expect(view.mediaCalls).toEqual(['log-1'])
      expect(win.document.querySelector('img')).toBeNull()
      expect(win.document.body.textContent).toContain('媒体暂不可用，请核对后端接入状态。')
    } finally {
      await view.cleanup()
    }
  })

  test('URL 转存：非法 URL 拦截并提示；合法提交透传草稿与回执', async () => {
    const view = await mount()
    try {
      const firstRow = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await view.click(firstRow)
      await _act(async () => undefined)

      await view.click(view.buttonByText('URL 转存')!)
      await _act(async () => undefined)

      // 先选免款决策（waive 金额恒 0），隔离 URL 校验分支。
      await view.labeledSelectOption('决策', '免款重排')
      await view.setInputValue(view.inputByLabel('媒体 URL')!, 'ftp://cdn.example.com/x')
      await view.setInputValue(view.textareaByLabel('原因')!, '免款重排')

      // 非法 URL：提交被拦截，不产生恢复请求。
      await view.click(view.buttonByText('恢复')!)
      await _act(async () => undefined)
      expect(view.urlCalls).toHaveLength(0)
      expect(win.document.body.textContent).toContain('URL 必须为 http/https 且域名非空。')

      // 合法 URL：提交后透传草稿，可选字段缺省省略。
      await view.setInputValue(view.inputByLabel('媒体 URL')!, 'https://cdn.example.com/media/poster.png')
      await view.click(view.buttonByText('恢复')!)
      await _act(async () => undefined)

      expect(view.urlCalls).toEqual([
        {
          logId: 'log-1',
          url: 'https://cdn.example.com/media/poster.png',
          providerRequestId: undefined,
          decision: 'waive',
          amountMicrocredits: 0,
          reason: '免款重排',
          idempotencyKey: expect.any(String),
        },
      ])
      expect(typeof view.urlCalls[0]?.idempotencyKey).toBe('string')
      expect(view.urlCalls[0]?.idempotencyKey).not.toBe('')
      // 幂等回放回执展示中文文案，不外露英文裸状态。
      expect(win.document.body.textContent).toContain('幂等回放（未重复执行）')
      expect(win.document.body.textContent).not.toContain('replayed')
      expect(win.document.body.textContent).toContain('恢复请求已提交。')
    } finally {
      await view.cleanup()
    }
  })

  test('恢复 / 查询 / URL 门禁：缺 task_id 三者全禁用；状态非 failed/succeeded 仅 URL 禁用；failed 可用', async () => {
    const missingTask = await mount({ detail: { taskId: '', taskStatus: 'succeeded' } })
    try {
      const row = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await missingTask.click(row)
      await _act(async () => undefined)
      expect(missingTask.buttonByText('恢复媒体')!.disabled).toBe(true)
      expect(missingTask.buttonByText('URL 转存')!.disabled).toBe(true)
      expect(missingTask.buttonByText('查询上游任务')!.disabled).toBe(true)
      expect(win.document.body.textContent).toContain(
        '仅当日志带 task_id 时可恢复媒体 / 查询上游任务',
      )
      expect(win.document.body.textContent).not.toContain(
        '仅当日志带 task_id 且任务状态为 failed 或 succeeded 时才可转存 URL',
      )
      await missingTask.click(missingTask.buttonByText('URL 转存')!)
      await _act(async () => undefined)
      expect(missingTask.urlCalls).toHaveLength(0)
    } finally {
      await missingTask.cleanup()
    }

    const running = await mount({ detail: { taskId: 'task-2', taskStatus: 'running' } })
    try {
      const row = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await running.click(row)
      await _act(async () => undefined)
      expect(running.buttonByText('恢复媒体')!.disabled).toBe(false)
      expect(running.buttonByText('查询上游任务')!.disabled).toBe(false)
      expect(running.buttonByText('URL 转存')!.disabled).toBe(true)
      expect(win.document.body.textContent).toContain(
        '仅当日志带 task_id 且任务状态为 failed 或 succeeded 时才可转存 URL',
      )
    } finally {
      await running.cleanup()
    }

    const emptyStatus = await mount({ detail: { taskId: 'task-3', taskStatus: '' } })
    try {
      const row = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await emptyStatus.click(row)
      await _act(async () => undefined)
      expect(emptyStatus.buttonByText('恢复媒体')!.disabled).toBe(false)
      expect(emptyStatus.buttonByText('查询上游任务')!.disabled).toBe(false)
      expect(emptyStatus.buttonByText('URL 转存')!.disabled).toBe(true)
    } finally {
      await emptyStatus.cleanup()
    }

    const failed = await mount({ detail: { taskId: 'task-4', taskStatus: 'failed' } })
    try {
      const row = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await failed.click(row)
      await _act(async () => undefined)
      expect(failed.buttonByText('恢复媒体')!.disabled).toBe(false)
      expect(failed.buttonByText('查询上游任务')!.disabled).toBe(false)
      expect(failed.buttonByText('URL 转存')!.disabled).toBe(false)
    } finally {
      await failed.cleanup()
    }
  })

  test('查询上游任务：详情抽屉打开弹窗并透传草稿，恢复结果如实展示', async () => {
    const view = await mount()
    try {
      const firstRow = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await view.click(firstRow)
      await _act(async () => undefined)

      await view.click(view.buttonByText('查询上游任务')!)
      await _act(async () => undefined)
      await view.click(view.buttonByText('查询')!)
      await _act(async () => undefined)

      expect(view.queryCalls).toEqual([
        {
          logId: 'log-1',
          providerRequestId: undefined,
          decision: undefined,
          amountMicrocredits: undefined,
          reason: undefined,
          idempotencyKey: expect.any(String),
        },
      ])
      expect(typeof view.queryCalls[0]?.idempotencyKey).toBe('string')
      expect(view.queryCalls[0]?.idempotencyKey).not.toBe('')
      // 成功后手工刷新：列表 / 统计被重新读取（无轮询）。
      expect(view.listQueries).toHaveLength(2)
      expect(view.statsQueries).toHaveLength(2)
      const body = win.document.body.textContent
      expect(body).toContain('已恢复')
      expect(body).toContain('task-1')
      expect(body).toContain('order-1')
      expect(body).toContain('poster.png')
    } finally {
      await view.cleanup()
    }
  })

  test('查询上游任务：409 冲突与 503 暂不可用展示不同分类文案', async () => {
    const conflict = await mount({ queryOutcome: { ok: false, reason: 'conflict' } })
    try {
      const firstRow = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await conflict.click(firstRow)
      await _act(async () => undefined)
      await conflict.click(conflict.buttonByText('查询上游任务')!)
      await _act(async () => undefined)
      await conflict.click(conflict.buttonByText('查询')!)
      await _act(async () => undefined)

      const body = win.document.body.textContent ?? ''
      expect(body).toContain('任务状态或幂等冲突；退款订单需选择退款决策，非退款订单不应携带决策')
      expect(body).not.toContain('查询链路未接通或服务暂不可用')
    } finally {
      await conflict.cleanup()
    }

    const unavailable = await mount({ queryOutcome: { ok: false, reason: 'unavailable' } })
    try {
      const firstRow = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await unavailable.click(firstRow)
      await _act(async () => undefined)
      await unavailable.click(unavailable.buttonByText('查询上游任务')!)
      await _act(async () => undefined)
      await unavailable.click(unavailable.buttonByText('查询')!)
      await _act(async () => undefined)

      const body = win.document.body.textContent ?? ''
      expect(body).toContain('查询链路未接通或服务暂不可用，请稍后重试')
      expect(body).not.toContain('任务状态或幂等冲突')
    } finally {
      await unavailable.cleanup()
    }
  })

  test('批量查询任务：勾选多条后逐条回执，成功 / 失败如实展示', async () => {
    const view = await mount()
    try {
      await view.click(view.buttonByText('批量查询任务')!)
      await _act(async () => undefined)

      const boxes = Array.from(
        win.document.querySelectorAll('input[type="checkbox"]'),
      ) as unknown as HTMLInputElement[]
      await view.click(boxes[0]!)
      await _act(async () => undefined)
      await view.click(boxes[1]!)
      await _act(async () => undefined)

      await view.click(view.buttonByText('查询')!)
      await _act(async () => undefined)

      expect(view.queryBatchCalls).toHaveLength(1)
      expect(view.queryBatchCalls[0]?.map((draft) => draft.logId)).toEqual(['log-1', 'log-2'])
      expect(
        view.queryBatchCalls[0]?.every(
          (draft) => typeof draft.idempotencyKey === 'string' && draft.idempotencyKey !== '',
        ),
      ).toBe(true)
      // 成功后手工刷新：列表 / 统计被重新读取（无轮询）。
      expect(view.listQueries).toHaveLength(2)
      expect(view.statsQueries).toHaveLength(2)
      const body = win.document.body.textContent
      expect(body).toContain('poster.png')
      expect(body).toContain('日志未关联任务')
      expect(body).toContain('任务状态或幂等冲突，或退款订单决策冲突')
      expect(body).toContain('请求非法：参数无效，或退款订单缺少 / 不应携带退款决策')
      expect(body).toContain('任务恢复失败')
      expect(body).toContain('未知错误，请稍后重试或核对后端接入状态')
      // 未知码回退通用失败文案，原始码不外露、不吞成成功。
      expect(body).not.toContain('some_unknown_code')
    } finally {
      await view.cleanup()
    }
  })

  test('操作筛选：应用后精确透传 operation（trim），重置后回到 null', async () => {
    const view = await mount()
    try {
      await view.setInputValue(view.inputByLabel('操作')!, '  text_to_image  ')
      await view.click(view.buttonByText('应用筛选')!)
      await _act(async () => undefined)
      expect(view.listQueries.at(-1)?.operation).toBe('text_to_image')
      expect(view.statsQueries.at(-1)?.operation).toBe('text_to_image')

      await view.click(view.buttonByText('重置')!)
      await _act(async () => undefined)
      expect(view.listQueries.at(-1)?.operation ?? null).toBeNull()
    } finally {
      await view.cleanup()
    }
  })

  test('列表展示：用户 / 渠道展示名优先，缺失回落裸 user / channel', async () => {
    const view = await mount()
    try {
      const rows = Array.from(win.document.querySelectorAll('tbody tr'))
      const firstCells = rows[0]!.querySelectorAll('td')
      const secondCells = rows[1]!.querySelectorAll('td')
      // COLUMNS：time, model, user, channel, kind, status → td[2]=user, td[3]=channel。
      expect(firstCells[2]!.textContent).toBe('展示名甲')
      expect(firstCells[3]!.textContent).toBe('渠道名甲')
      expect(secondCells[2]!.textContent).toBe('u1')
      expect(secondCells[3]!.textContent).toBe('ch-1')
    } finally {
      await view.cleanup()
    }
  })

  test('详情抽屉展示 id / capability / traceId / requestId / 媒体资源字段', async () => {
    const view = await mount({
      detail: {
        capability: 'image',
        traceId: 'trace-1',
        requestId: 'req-1',
        mediaResourceId: 'media-res-1',
        mediaKind: 'image',
        mediaName: 'poster.png',
      },
    })
    try {
      const row = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await view.click(row)
      await _act(async () => undefined)
      const body = win.document.body.textContent
      expect(body).toContain('日志 ID')
      expect(body).toContain('log-1')
      expect(body).toContain('能力')
      expect(body).toContain('trace-1')
      expect(body).toContain('req-1')
      expect(body).toContain('media-res-1')
      expect(body).toContain('poster.png')
    } finally {
      await view.cleanup()
    }
  })

  test('单条媒体恢复成功后手工刷新：列表 / 统计 / 详情重新读取（无轮询）', async () => {
    const view = await mount()
    try {
      const row = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await view.click(row)
      await _act(async () => undefined)
      expect(view.getDetailCalls()).toBe(1)

      await view.click(view.buttonByText('恢复媒体')!)
      await _act(async () => undefined)
      await view.labeledSelectOption('决策', '免款重排')
      await view.setInputValue(view.labeledTextarea('原因')!, '免款重排')
      await view.click(view.buttonByText('恢复')!)
      await _act(async () => undefined)

      expect(view.recoverMediaCalls).toHaveLength(1)
      expect(view.listQueries).toHaveLength(2)
      expect(view.statsQueries).toHaveLength(2)
      expect(view.getDetailCalls()).toBe(2)
    } finally {
      await view.cleanup()
    }
  })

  test('批量媒体恢复成功后手工刷新：列表 / 统计重新读取（无轮询）', async () => {
    const view = await mount()
    try {
      await view.click(view.buttonByText('批量恢复')!)
      await _act(async () => undefined)

      const boxes = Array.from(
        win.document.querySelectorAll('input[type="checkbox"]'),
      ) as unknown as HTMLInputElement[]
      await view.click(boxes[0]!)
      await _act(async () => undefined)
      await view.click(boxes[1]!)
      await _act(async () => undefined)

      await view.labeledSelectOption('决策', '免款重排')
      await view.setInputValue(view.labeledTextarea('原因')!, '免款重排')
      await view.click(view.buttonByText('恢复')!)
      await _act(async () => undefined)

      expect(view.batchRecoverCalls).toHaveLength(1)
      expect(view.batchRecoverCalls[0]?.map((draft) => draft.logId)).toEqual(['log-1', 'log-2'])
      expect(view.listQueries).toHaveLength(2)
      expect(view.statsQueries).toHaveLength(2)
    } finally {
      await view.cleanup()
    }
  })

  test('幂等键：单条恢复弹窗打开预填；同次打开稳定；关闭重开换新；清空提交省略', async () => {
    const view = await mount()
    try {
      const row = win.document.querySelector('tbody tr') as unknown as HTMLElement
      await view.click(row)
      await _act(async () => undefined)

      await view.click(view.buttonByText('恢复媒体')!)
      await _act(async () => undefined)
      const firstKey = view.labeledInput('幂等键（可选）')!.value
      expect(typeof firstKey).toBe('string')
      expect(firstKey).not.toBe('')

      // 同一次打开内提交，键保持不变。
      await view.labeledSelectOption('决策', '免款重排')
      await view.setInputValue(view.labeledTextarea('原因')!, '免款重排')
      await view.click(view.buttonByText('恢复')!)
      await _act(async () => undefined)
      expect(view.recoverMediaCalls[0]?.idempotencyKey).toBe(firstKey)

      // 关闭弹窗后重新打开，换新键。
      await view.click(view.buttonByText('取消')!)
      await _act(async () => undefined)
      await view.click(view.buttonByText('恢复媒体')!)
      await _act(async () => undefined)
      const reopenedKey = view.labeledInput('幂等键（可选）')!.value
      expect(reopenedKey).not.toBe(firstKey)

      // 清空幂等键后提交，省略为 undefined。
      await view.setInputValue(view.labeledInput('幂等键（可选）')!, '')
      await view.labeledSelectOption('决策', '免款重排')
      await view.setInputValue(view.labeledTextarea('原因')!, '免款重排')
      await view.click(view.buttonByText('恢复')!)
      await _act(async () => undefined)
      expect(view.recoverMediaCalls[1]?.idempotencyKey).toBeUndefined()
    } finally {
      await view.cleanup()
    }
  })

  test('批量恢复弹窗：关闭重开换新幂等键', async () => {
    const view = await mount()
    try {
      await view.click(view.buttonByText('批量恢复')!)
      await _act(async () => undefined)
      const firstKey = view.labeledInput('幂等键（可选）')!.value
      expect(firstKey).not.toBe('')

      await view.click(view.buttonByText('取消')!)
      await _act(async () => undefined)

      await view.click(view.buttonByText('批量恢复')!)
      await _act(async () => undefined)
      expect(view.labeledInput('幂等键（可选）')!.value).not.toBe(firstKey)
    } finally {
      await view.cleanup()
    }
  })
})
