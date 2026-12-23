import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type { AnalyticsLogQuery, AnalyticsOverview } from '../../model/types'

/**
 * 运行总览挂载回归（经 AdminPage → AdminShell → useAdminConfigData → OverviewPane）：
 * - 真实结构数据渲染 KPI / 趋势 / 模型 / 用户 / 失败归因表；
 * - 导出走默认查询并触发设备下载；未接通 / 聚合失败走空态，不造假指标。
 */

const win = new Window({ url: 'http://localhost:5274/admin' })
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

const OVERVIEW: AnalyticsOverview = {
  from: '2026-11-22T00:00:00Z',
  to: '2026-12-22T00:00:00Z',
  kpi: {
    total: 10,
    succeeded: 8,
    failed: 2,
    successRate: 0.8,
    avgLatencyMs: 120,
    p95LatencyMs: 320,
    uniqueUsers: 3,
  },
  trend: [
    { day: '2026-12-21', requests: 4, succeeded: 3, failed: 1, successRate: 0.75, avgLatencyMs: 110 },
  ],
  models: [
    { model: 'm1', capability: 'image', requests: 10, succeeded: 8, failed: 2, successRate: 0.8, uniqueUsers: 3, avgLatencyMs: 120 },
  ],
  users: [
    { userId: 'u1', requests: 5, succeeded: 4, failed: 1, successRate: 0.8, lastSeenAt: '2026-12-21T10:00:00Z' },
  ],
  failures: [
    { model: 'm1', capability: 'image', errorSummary: 'boom', count: 2, lastSeenAt: '2026-12-21T10:00:00Z' },
  ],
}

const EMPTY_QUERY: AnalyticsLogQuery = {
  page: 1,
  pageSize: 20,
  status: null,
  model: null,
  user: null,
  channel: null,
  capability: null,
  keyword: null,
  from: null,
  to: null,
}

async function mount(options: { overview?: AnalyticsOverview | null; exportBlob?: Blob | null } = {}) {
  const exportQueries: AnalyticsLogQuery[] = []
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    getAnalyticsOverview: async () =>
      options.overview === undefined ? OVERVIEW : options.overview,
    exportCallLogsCsv: async (query) => {
      exportQueries.push(query)
      return options.exportBlob === undefined
        ? new Blob(['id\nlog-1'], { type: 'text/csv' })
        : options.exportBlob
    },
  }
  const device = createFakeDevicePorts()
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(
    DeviceProvider,
    { ports: device },
    _createElement(MemoryRouter, { initialEntries: ['/admin'] }, _createElement(AdminPage, { ports })),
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
  const buttonByText = (text: string) =>
    Array.from(win.document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === text,
    ) as HTMLButtonElement | undefined

  return {
    exportQueries,
    device,
    click,
    buttonByText,
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('OverviewPane：真实分析看板', () => {
  test('渲染 KPI / 趋势 / 模型 / 用户 / 失败归因统计行', async () => {
    const view = await mount()
    try {
      const body = win.document.body.textContent ?? ''
      // KPI 数值。
      expect(body).toContain('10')
      expect(body).toContain('8')
      expect(body).toContain('2')
      expect(body).toContain('120')
      expect(body).toContain('320')
      expect(body).toContain('3')
      // 趋势 / 模型 / 用户 / 失败行标识。
      expect(body).toContain('2026-12-21')
      expect(body).toContain('m1')
      expect(body).toContain('u1')
      expect(body).toContain('boom')
      // 各分区标题存在。
      expect(body).toContain('按日趋势')
      expect(body).toContain('模型统计')
      expect(body).toContain('用户统计')
      expect(body).toContain('失败归因')
    } finally {
      await view.cleanup()
    }
  })

  test('导出按默认查询请求明细 CSV 并触发设备下载', async () => {
    const view = await mount()
    try {
      const exportButton = view.buttonByText('导出请求明细 CSV')!
      await view.click(exportButton)
      await _act(async () => undefined)

      expect(view.exportQueries).toEqual([EMPTY_QUERY])
      expect(view.device.downloads).toEqual([{ url: expect.any(String), filename: 'api-call-logs.csv' }])
    } finally {
      await view.cleanup()
    }
  })

  test('聚合未接通走空态，不渲染假指标', async () => {
    const view = await mount({ overview: null })
    try {
      const body = win.document.body.textContent ?? ''
      expect(body).toContain('运行总览暂不可用')
      expect(body).not.toContain('按日趋势')
    } finally {
      await view.cleanup()
    }
  })

  test('导出未接通给出 warning 提示，不假装成功', async () => {
    const view = await mount({ exportBlob: null })
    try {
      const exportButton = view.buttonByText('导出请求明细 CSV')!
      await view.click(exportButton)
      await _act(async () => undefined)

      expect(view.device.downloads).toEqual([])
      expect(win.document.body.textContent).toContain('明细导出暂不可用，请核对后端接入状态。')
    } finally {
      await view.cleanup()
    }
  })
})
