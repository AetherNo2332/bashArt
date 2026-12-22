import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type { AdminRow, AnalyticsLogQuery } from '../../model/types'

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
  mediaResourceId: 'media-1',
  mediaKind: index === 0 ? 'image' : '',
  mediaName: index === 0 ? 'poster.png' : '',
}))

async function mount(options: { mediaBlob?: Blob | null } = {}) {
  const listQueries: AnalyticsLogQuery[] = []
  const statsQueries: AnalyticsLogQuery[] = []
  const exportQueries: AnalyticsLogQuery[] = []
  const mediaCalls: string[] = []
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
    getCallLogDetail: async (id) => ({ ...ROWS[0], id }),
    listChannels: async () => ({ rows: [{ id: 'ch-1', name: 'Channel 1' }], total: 1, page: 1 }),
    exportCallLogsCsv: async (query) => {
      exportQueries.push(query)
      return new Blob(['id\nlog-1'], { type: 'text/csv' })
    },
    readCallLogMedia: async (id) => {
      mediaCalls.push(id)
      return mediaBlob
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
  const setInputValue = async (input: HTMLInputElement, value: string) => {
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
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

  return {
    listQueries,
    statsQueries,
    exportQueries,
    mediaCalls,
    device,
    click,
    setInputValue,
    buttonByText,
    inputByLabel,
    selectOption,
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
      expect(view.listQueries.at(-1)?.from ?? null).toBeNull()
      expect(view.listQueries.at(-1)?.to ?? null).toBeNull()
      expect((view.inputByLabel('关键词') as HTMLInputElement).value).toBe('')
      expect((view.inputByLabel('模型') as HTMLInputElement).value).toBe('')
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
})
