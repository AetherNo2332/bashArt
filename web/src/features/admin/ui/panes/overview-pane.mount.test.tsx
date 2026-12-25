import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type {
  AnalyticsLogQuery,
  AnalyticsOverview,
  AdminActivityMetrics,
  AdminOrderMetrics,
} from '../../model/types'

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

const METRICS: AdminOrderMetrics = {
  total: {
    orders: 10,
    settledOrders: 8,
    revenueMicrocredits: 6_000_000,
    knownCostOrders: 7,
    unknownCostOrders: 3,
    costMicrocredits: 2_000_000,
    profitMicrocredits: 4_000_000,
    profitMarginBps: 6_667,
    costCoverageBps: 8_750,
  },
  groups: [
    {
      capability: 'image',
      bucket: {
        orders: 6,
        settledOrders: 5,
        revenueMicrocredits: 4_000_000,
        knownCostOrders: 4,
        unknownCostOrders: 2,
        costMicrocredits: 1_500_000,
        profitMicrocredits: 2_500_000,
        profitMarginBps: 6_250,
        costCoverageBps: 8_000,
      },
    },
  ],
}

const ACTIVITY: AdminActivityMetrics = {
  asOf: '2026-12-25',
  scope: 'login_active',
  windowDays: 30,
  dau: { current: 3, previous: 2, delta: 1, rateBps: 5000 },
  wau: { current: 12, previous: 10, delta: 2, rateBps: 2000 },
  mau: { current: 30, previous: 30, delta: 0, rateBps: null },
  trend: [
    { day: '2026-12-24', activeUsers: 2, logins: 4 },
    { day: '2026-12-25', activeUsers: 3, logins: 5 },
  ],
}

async function mount(
  options: {
    overview?: AnalyticsOverview | null
    exportBlob?: Blob | null
    metrics?: AdminOrderMetrics | null
    activity?: AdminActivityMetrics | null
  } = {},
) {
  const exportQueries: AnalyticsLogQuery[] = []
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    getAnalyticsOverview: async () =>
      options.overview === undefined ? OVERVIEW : options.overview,
    getOrderMetrics: async () => (options.metrics === undefined ? null : options.metrics),
    getActivityMetrics: async () => (options.activity === undefined ? null : options.activity),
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

  test('成本/利润概览渲染收入/成本/利润、利润率与覆盖率，提示未知成本订单', async () => {
    const view = await mount({ metrics: METRICS })
    try {
      await _act(async () => undefined)
      const body = win.document.body.textContent ?? ''
      expect(body).toContain('成本与利润')
      // BPS → 百分比：6667 bps = 66.7%，8750 bps = 87.5%。
      expect(body).toContain('66.7%')
      expect(body).toContain('87.5%')
      expect(body).toContain('3 单成本未知，未计入成本与利润合计')
      // 分组明细：image 能力桶覆盖率 80.0%。
      expect(body).toContain('image')
      expect(body).toContain('80.0%')
    } finally {
      await view.cleanup()
    }
  })

  test('成本/利润概览未接通走 warning 提示，不渲染假指标', async () => {
    const view = await mount({ metrics: null })
    try {
      await _act(async () => undefined)
      const body = win.document.body.textContent ?? ''
      expect(body).toContain('成本/利润概览暂不可用，请核对后端接入状态。')
      expect(body).not.toContain('66.7%')
    } finally {
      await view.cleanup()
    }
  })

  test('活跃用户区块渲染 DAU/WAU/MAU、环比与逐日趋势，rateBps=null 显示短横不造 0%', async () => {
    const view = await mount({ activity: ACTIVITY })
    try {
      await _act(async () => undefined)
      const body = win.document.body.textContent ?? ''
      // 口径说明：登录活跃，非业务真实使用活跃。
      expect(body).toContain('登录活跃')
      // 当前值。
      expect(body).toContain('3')
      expect(body).toContain('12')
      expect(body).toContain('30')
      // 增减：+1 / +2 / 0。
      expect(body).toContain('+1')
      expect(body).toContain('+2')
      // BPS → 百分比：5000 bps = 50.0%，2000 bps = 20.0%。
      expect(body).toContain('50.0%')
      expect(body).toContain('20.0%')
      // 上期为 0：rate_bps=null 显示短横，不渲染 0%。
      expect(body).toContain('环比 —')
      // 趋势行：日期 + 活跃用户 + 登录次数。
      expect(body).toContain('2026-12-24')
      expect(body).toContain('2026-12-25')
      expect(body).toContain('4')
      expect(body).toContain('5')
    } finally {
      await view.cleanup()
    }
  })

  test('活跃指标未接通走 warning 提示，不渲染假指标', async () => {
    const view = await mount({ activity: null })
    try {
      await _act(async () => undefined)
      const body = win.document.body.textContent ?? ''
      expect(body).toContain('活跃指标未接线或暂不可用，请核对后端接入状态。')
      expect(body).not.toContain('50.0%')
    } finally {
      await view.cleanup()
    }
  })

  test('趋势全 0 时正常渲染 0，不提示空态也不造数据', async () => {
    const zeroActivity: AdminActivityMetrics = {
      ...ACTIVITY,
      trend: [{ day: '2026-12-25', activeUsers: 0, logins: 0 }],
    }
    const view = await mount({ activity: zeroActivity })
    try {
      await _act(async () => undefined)
      const body = win.document.body.textContent ?? ''
      expect(body).toContain('2026-12-25')
      expect(body).not.toContain('窗口内暂无登录活跃。')
    } finally {
      await view.cleanup()
    }
  })
})
