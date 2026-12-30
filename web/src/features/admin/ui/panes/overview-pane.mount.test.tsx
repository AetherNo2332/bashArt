import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type {
  AnalyticsOverview,
  AdminActivityMetrics,
  AdminOrderMetrics,
} from '../../model/types'

/**
 * 运行总览挂载回归（经 AdminPage → AdminShell → useAdminConfigData → OverviewPane）：
 * - 真实结构数据渲染 KPI / 趋势 / 模型 / 用户 / 失败归因表；
 * - 概览 CSV 在本地纯函数生成并触发设备下载，不调用明细导出端口；未接通 / 聚合失败走空态，不造假指标。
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
    { model: 'm1', capability: 'image', requests: 10, succeeded: 8, failed: 2, successRate: 0.8, uniqueUsers: 3, avgLatencyMs: 120, p50LatencyMs: 90, p95LatencyMs: 280 },
    { model: 'm2', capability: 'video', requests: 2, succeeded: 2, failed: 0, successRate: 1, uniqueUsers: 1, avgLatencyMs: 160 },
  ],
  users: [
    { userId: 'u1', requests: 5, succeeded: 4, failed: 1, successRate: 0.8, lastSeenAt: '2026-12-21T10:00:00Z', userDisplayName: '张三', topModels: ['m1', 'm2'] },
    { userId: 'u2', requests: 3, succeeded: 3, failed: 0, successRate: 1, lastSeenAt: '2026-12-20T09:00:00Z' },
  ],
  failures: [
    { model: 'm1', capability: 'image', errorType: 'timeout', errorSummary: 'boom', count: 2, lastSeenAt: '2026-12-21T10:00:00Z' },
    { model: 'm1', capability: 'image', errorType: 'rate_limit', errorSummary: 'boom', count: 1, lastSeenAt: '2026-12-21T09:30:00Z' },
  ],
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
    metrics?: AdminOrderMetrics | null
    activity?: AdminActivityMetrics | null
    /** 提供后 `createObjectUrl` 抛错，模拟下载链路异常兜底。 */
    downloadError?: Error
  } = {},
) {
  let exportCalls = 0
  const capturedBlobs: Blob[] = []
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    getAnalyticsOverview: async () =>
      options.overview === undefined ? OVERVIEW : options.overview,
    getOrderMetrics: async () => (options.metrics === undefined ? null : options.metrics),
    getActivityMetrics: async () => (options.activity === undefined ? null : options.activity),
    // 概览导出走本地纯函数；该明细端口不应被调用，被调即记一次并抛错。
    exportCallLogsCsv: async () => {
      exportCalls += 1
      throw new Error('exportCallLogsCsv must not be called for overview export')
    },
  }
  const device = createFakeDevicePorts()
  const createObjectUrl = device.download.createObjectUrl.bind(device.download)
  device.download.createObjectUrl = (blob: Blob) => {
    if (options.downloadError) throw options.downloadError
    capturedBlobs.push(blob)
    return createObjectUrl(blob)
  }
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
    exportCalls,
    capturedBlobs,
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

/** 按表头文案定位一张明细表，返回其 tbody 行。 */
function tableRows(headerText: string): HTMLTableRowElement[] {
  const tables = Array.from(win.document.querySelectorAll('table'))
  const table = tables.find((candidate) => candidate.textContent?.includes(headerText))
  return table
    ? (Array.from(table.querySelectorAll('tbody tr')) as unknown as HTMLTableRowElement[])
    : []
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
      expect(body).toContain('张三')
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

  test('本地生成概览 CSV 并触发设备下载，不调用明细导出端口', async () => {
    const view = await mount()
    try {
      const exportButton = view.buttonByText('导出概览 CSV')!
      await view.click(exportButton)
      await _act(async () => undefined)

      expect(view.exportCalls).toBe(0)
      expect(view.device.downloads).toEqual([
        { url: expect.any(String), filename: 'overview-analytics-20261122-20261222.csv' },
      ])
      // 下载 Blob 文本：21 列表头 + kpi/trend/model/user/failure 段行。
      expect(view.capturedBlobs).toHaveLength(1)
      const csv = await view.capturedBlobs[0]!.text()
      const headerLine = csv.split('\n')[0]
      expect(headerLine).toContain('section')
      expect(headerLine).toContain('window_from')
      expect(headerLine).toContain('p50_latency_ms')
      expect(headerLine).toContain('p95_latency_ms')
      expect(headerLine).toContain('error_type')
      expect(headerLine).toContain('top_models')
      expect(csv).toContain('kpi')
      expect(csv).toContain('trend')
      expect(csv).toContain('model')
      expect(csv).toContain('user')
      expect(csv).toContain('failure')
      expect(win.document.body.textContent).toContain('概览 CSV 已开始下载。')
    } finally {
      await view.cleanup()
    }
  })

  test('聚合未接通走空态，不渲染假指标，也不出现导出按钮', async () => {
    const view = await mount({ overview: null })
    try {
      const body = win.document.body.textContent ?? ''
      expect(body).toContain('运行总览暂不可用')
      expect(body).not.toContain('按日趋势')
      expect(view.buttonByText('导出概览 CSV')).toBeUndefined()
    } finally {
      await view.cleanup()
    }
  })

  test('聚合行数超 200 时提示 warning，不生成文件也不调用端口', async () => {
    const trend = Array.from({ length: 201 }, (_, index) => ({
      day: `2026-12-${String(index + 1).padStart(2, '0')}`,
      requests: 1,
      succeeded: 1,
      failed: 0,
      successRate: 1,
      avgLatencyMs: 100,
    }))
    const overview: AnalyticsOverview = { ...OVERVIEW, trend, models: [], users: [], failures: [] }
    const view = await mount({ overview })
    try {
      const exportButton = view.buttonByText('导出概览 CSV')!
      await view.click(exportButton)
      await _act(async () => undefined)

      expect(view.exportCalls).toBe(0)
      expect(view.device.downloads).toEqual([])
      expect(view.capturedBlobs).toEqual([])
      expect(win.document.body.textContent).toContain('当前聚合行数超过 200 行上限，未生成文件。')
    } finally {
      await view.cleanup()
    }
  })

  test('下载链路抛错时提示生成失败，不假装成功', async () => {
    const view = await mount({ downloadError: new Error('object url unavailable') })
    try {
      const exportButton = view.buttonByText('导出概览 CSV')!
      await view.click(exportButton)
      await _act(async () => undefined)

      expect(view.exportCalls).toBe(0)
      expect(view.device.downloads).toEqual([])
      expect(win.document.body.textContent).toContain('概览 CSV 生成失败，请稍后重试。')
    } finally {
      await view.cleanup()
    }
  })

  test('模型表渲染 P50/P95 时延列，缺省显示短横', async () => {
    const view = await mount()
    try {
      const rows = tableRows('P50 时延（ms）')
      expect(rows).toHaveLength(2)
      const m1 = rows.find((row) => row.textContent?.includes('m1'))!
      const m2 = rows.find((row) => row.textContent?.includes('m2'))!
      expect(m1.textContent).toContain('90')
      expect(m1.textContent).toContain('280')
      // m2 缺 p50/p95：对应单元格渲染短横，不造 0。
      expect(m2.textContent).toContain('—')
    } finally {
      await view.cleanup()
    }
  })

  test('用户表首列回落展示 userId，常用模型按逗号连接，缺省显示短横', async () => {
    const view = await mount()
    try {
      const rows = tableRows('常用模型')
      expect(rows).toHaveLength(2)
      const u1 = rows.find((row) => row.textContent?.includes('张三'))!
      const u2 = rows.find((row) => row.textContent?.includes('u2'))!
      expect(u1.textContent).toContain('m1, m2')
      // u2 无 displayName / topModels：首列回落 userId，常用模型短横。
      expect(u2.textContent).toContain('—')
    } finally {
      await view.cleanup()
    }
  })

  test('失败表渲染错误类型；同 model+errorSummary 不同 errorType 两行都保留', async () => {
    const view = await mount()
    try {
      const rows = tableRows('错误类型')
      expect(rows).toHaveLength(2)
      expect(rows[0]!.textContent).toContain('timeout')
      expect(rows[1]!.textContent).toContain('rate_limit')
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
