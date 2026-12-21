import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AdminPorts } from '../../model/ports'

/**
 * 运行总览挂载回归（真实端口契约的窄 fake）：
 * - KPI 来自真实读轴（请求统计 / 用户 / 渠道 / 支付 / 登录日志总量），不可用项显示 —；
 * - 有请求数据时按日读取趋势并渲染 SVG，有失败与渠道异常时“需要关注”给异常计数；
 * - 切换时间范围会以新的 from/to 重读；
 * - 所有端口都不可用时只显示诚实缺口提示，不造假数字。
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
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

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
let OverviewPane: typeof import('./overview-pane')['OverviewPane']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ MemoryRouter } = await import('react-router-dom'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ OverviewPane } = await import('./overview-pane'))
})

async function flush(): Promise<void> {
  await _act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0))
    await new Promise((resolve) => setTimeout(resolve, 0))
    for (let index = 0; index < 8; index++) await Promise.resolve()
  })
}

async function mount(ports: AdminPorts, device = createFakeDevicePorts()) {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  await _act(async () => {
    root.render(
      _createElement(
        DeviceProvider,
        { ports: device },
        _createElement(MemoryRouter, null, _createElement(OverviewPane, { ports })),
      ),
    )
  })
  await flush()
  return { host, root, device }
}

describe('OverviewPane 运行总览看板', () => {
  test('KPI / 异常计数 / 趋势图来自真实读轴；切换范围重读', async () => {
    const queries: Array<{ from?: string | null; to?: string | null }> = []
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getCallLogStats: async (query) => {
        queries.push({ from: query.from, to: query.to })
        return { total: 4, succeeded: 3, failed: 1, avgLatencyMs: 1200 }
      },
      listUsers: async () => ({ rows: [], total: 2, page: 1 }),
      listChannels: async () => ({ rows: [], total: 3, page: 1 }),
      listPayments: async () => ({ rows: [], total: 5, page: 1 }),
      listLoginLogs: async () => ({ rows: [], total: 7, page: 1 }),
      listChannelHealth: async () => [
        {
          channelId: 'c1',
          channelName: 'Primary',
          enabled: true,
          calls24h: 2,
          success24h: 1,
          failure24h: 1,
          calls7d: 3,
          success7d: 2,
          failure7d: 1,
          lastFailureAt: '2026-12-20T10:00:00Z',
          recentFailures: [],
        },
      ],
    }
    const device = createFakeDevicePorts()
    const { host, root } = await mount(ports, device)
    const kpi = (id: string) => host.querySelector(`[data-overview-kpi="${id}"]`)?.textContent ?? ''
    expect(kpi('users')).toContain('2')
    expect(kpi('requests')).toContain('4')
    expect(kpi('quality')).toContain('75.0%')
    expect(kpi('latency')).toContain('1.2 s')
    expect(kpi('failed')).toContain('1')
    expect(kpi('channels')).toContain('3')
    expect(kpi('payments')).toContain('5')
    expect(kpi('login-logs')).toContain('7')
    expect(host.textContent).toContain('2 项异常')
    expect(host.querySelector('[data-overview-trend-chart]')).not.toBeNull()
    expect(host.querySelector('[data-overview-trend-chart] svg')).not.toBeNull()
    expect(queries.length).toBeGreaterThan(1)

    const exportButton = [...host.querySelectorAll('button')].find(
      (button) => button.textContent?.trim() === '导出 CSV',
    )
    expect(exportButton).toBeDefined()
    await _act(async () => {
      exportButton?.click()
    })
    expect(device.downloads.length).toBe(1)
    expect(device.downloads[0]?.filename).toMatch(/^overview-\d{4}-\d{2}-\d{2}-\d{4}-\d{2}-\d{2}\.csv$/)
    expect(device.revokedObjectUrls.length).toBe(1)
    expect(device.activeObjectUrls.size).toBe(0)
    expect(host.textContent).toContain('总览趋势已导出为 CSV。')

    const before = queries.length
    const sevenDay = [...host.querySelectorAll('button')].find((button) => button.textContent?.trim() === '7天')
    expect(sevenDay).toBeDefined()
    await _act(async () => {
      sevenDay?.click()
    })
    await flush()
    expect(queries.length).toBeGreaterThan(before)

    await _act(async () => {
      root.unmount()
    })
    host.remove()
  })

  test('端口全部不可用：显示诚实缺口，不造假数值', async () => {
    const { host, root } = await mount(createUnavailableAdminPorts())
    expect(host.textContent).toContain('总览数据暂不可用')
    expect(host.querySelector('[data-overview-kpi="requests"]')?.textContent).toContain('—')
    expect(host.querySelector('[data-overview-trend-chart]')).toBeNull()
    await _act(async () => {
      root.unmount()
    })
    host.remove()
  })
})
