import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AdminPorts } from '../../model/ports'
import type { PaymentsWorkspace } from './payments-workspace'

/**
 * 支付 / 额度工作区挂载回归：
 * 默认落在支付渠道面板，五个 Segmented 视图各自接通对应面板或 ConfigList 读轴；
 * 提供 fake AdminPorts 时全程不出现未接通告警与空态兜底。
 */

const win = new Window({ url: 'http://localhost:5274/admin/payments' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLFormElement = win.HTMLFormElement
scope.DocumentFragment = win.DocumentFragment
scope.SVGElement = win.SVGElement
scope.PointerEvent = win.PointerEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
scope.MutationObserver = win.MutationObserver
class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

type ReactModule = typeof import('react')

let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: typeof import('react-dom/client')['createRoot']
let DeviceProvider: typeof import('@/shared/device/device-context')['DeviceProvider']
let TooltipProvider: typeof import('@/shared/ui/tooltip')['TooltipProvider']
let createFakeDevicePorts: typeof import('@/foundation/device')['createFakeDevicePorts']
let createUnavailableAdminPorts: typeof import('../../api/unavailable-ports')['createUnavailableAdminPorts']
let initI18n: typeof import('@/i18n')['initI18n']
let changeLocale: typeof import('@/i18n')['changeLocale']
let Workspace: typeof PaymentsWorkspace

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ TooltipProvider } = await import('@/shared/ui/tooltip'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ initI18n, changeLocale } = await import('@/i18n'))
  ;({ PaymentsWorkspace: Workspace } = await import('./payments-workspace'))
  await initI18n()
  await changeLocale('zh-CN')
})

const CATALOG = [
  {
    id: 'alipay',
    label: 'Alipay Direct',
    icon: 'alipay',
    checkoutMode: 'redirect',
    checkoutModeOptions: ['redirect'],
    capabilities: { queryOrder: true, closeOrder: true, tradeBill: true },
    capabilitiesByVersion: {},
    settlementCurrencies: ['CNY'],
    identityFields: [],
    expiryPolicy: { defaultMinutes: 30, minMinutes: 5, maxMinutes: 120 },
    fields: [],
    paymentMethods: { alipay: 'Alipay' },
    methodsField: '',
  },
]

const CHANNEL_CONFIG = {
  channelId: 'alipay',
  enabled: true,
  version: 1,
  closeAfterMinutes: 30,
  fields: [],
  status: 'configured',
  updatedAt: '2026-12-20T10:00:00Z',
  updatedBy: 'admin',
}

const PAYMENT_ROW = {
  id: 'pay-1',
  order: 'PAY-1001',
  user: 'alice',
  amount: '19.90',
  status: 'paid',
  time: '2026-12-20T10:00:00Z',
}

const RECONCILIATION_ROW = {
  id: 'run-1',
  day: '2026-12-17',
  checked: 12,
  mismatched: 1,
  status: 'done',
  time: '2026-12-18T01:00:00Z',
}

const PRODUCT_ROW = {
  id: 'prod-1',
  name: 'Starter Pack',
  kind: 'credits',
  price: '9.90',
  stock: 100,
  status: 'active',
}

function createFakePorts(): AdminPorts {
  return {
    ...createUnavailableAdminPorts(),
    listPaymentChannelCatalog: async () => CATALOG,
    listPaymentChannelConfigs: async () => [CHANNEL_CONFIG],
    listPaymentProducts: async () => ({ rows: [PRODUCT_ROW], total: 1, page: 1 }),
    getPaymentSettings: async () => ({
      defaultCurrency: 'CNY',
      usdCnyRateMicros: 7_200_000,
      updatedAt: '2026-12-20T10:00:00Z',
      updatedBy: 'admin',
    }),
    listPayments: async () => ({ rows: [PAYMENT_ROW], total: 1, page: 1 }),
    listPaymentReconciliations: async () => ({ rows: [RECONCILIATION_ROW], total: 1, page: 1 }),
  }
}

async function mount(ports: AdminPorts = createFakePorts()) {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        DeviceProvider,
        { ports: createFakeDevicePorts() },
        createElement(TooltipProvider, null, createElement(Workspace, { ports })),
      ),
    )
  })
  await flush()
  return {
    host,
    unmount: () => {
      root.unmount()
      host.remove()
    },
  }
}

async function flush() {
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })
}

interface ButtonQueryRoot {
  querySelectorAll(selector: string): ArrayLike<{ textContent: string | null }>
}

function buttonByText(root: ButtonQueryRoot, text: string): HTMLButtonElement | undefined {
  const found = Array.from(root.querySelectorAll('button')).find(
    (button) => (button.textContent ?? '').trim() === text,
  )
  return found as unknown as HTMLButtonElement | undefined
}

async function switchView(host: ButtonQueryRoot, label: string) {
  const button = buttonByText(host, label)
  expect(button).toBeTruthy()
  await act(async () => {
    button?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
  })
  await flush()
}

describe('PaymentsWorkspace：支付 / 额度单入口五视图', () => {
  test('默认视图渲染支付渠道专有面板内容与五个视图切换入口', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const mounted = await mount()
    try {
      const text = mounted.host.textContent ?? ''
      expect(buttonByText(mounted.host, zh['admin.config.payment-channels.title'])).toBeTruthy()
      expect(buttonByText(mounted.host, zh['admin.config.payment-products.title'])).toBeTruthy()
      expect(buttonByText(mounted.host, zh['admin.config.payment-settings.title'])).toBeTruthy()
      expect(buttonByText(mounted.host, zh['admin.config.payments.title'])).toBeTruthy()
      expect(buttonByText(mounted.host, zh['admin.config.payment-reconciliations.title'])).toBeTruthy()
      expect(text).toContain(zh['admin.action.refreshPaymentChannelCatalog'])
      expect(text).toContain(zh['admin.column.channel'])
      expect(text).toContain('Alipay Direct')
      expect(text).not.toContain(zh['admin.dialog.paymentChannel.unavailable'])
    } finally {
      mounted.unmount()
    }
  })

  test('切到支付订单 / 支付对账时渲染对应 ConfigList 与行', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const mounted = await mount()
    try {
      await switchView(mounted.host, zh['admin.config.payments.title'])
      let headers = Array.from(mounted.host.querySelectorAll('thead th')).map((th) =>
        th.textContent?.trim(),
      )
      expect(headers).toContain(zh['admin.column.order'])
      expect(mounted.host.textContent ?? '').toContain('PAY-1001')

      await switchView(mounted.host, zh['admin.config.payment-reconciliations.title'])
      headers = Array.from(mounted.host.querySelectorAll('thead th')).map((th) =>
        th.textContent?.trim(),
      )
      expect(headers).toContain(zh['admin.column.day'])
      expect(mounted.host.textContent ?? '').toContain('2026-12-17')
      expect(mounted.host.textContent ?? '').toContain('12')
      expect(mounted.host.textContent ?? '').toContain('1')
    } finally {
      mounted.unmount()
    }
  })

  test('切到充值商品 / 支付设置时渲染对应专有面板', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const mounted = await mount()
    try {
      await switchView(mounted.host, zh['admin.config.payment-products.title'])
      expect(mounted.host.textContent ?? '').toContain(zh['admin.action.createPaymentProduct'])
      expect(mounted.host.textContent ?? '').toContain('Starter Pack')

      await switchView(mounted.host, zh['admin.config.payment-settings.title'])
      const text = mounted.host.textContent ?? ''
      expect(text).toContain(zh['admin.field.defaultCurrency'])
      expect(text).toContain(zh['admin.action.updatePaymentSettings'])
      const input = mounted.host.querySelector('#payment-settings-defaultCurrency') as
        | HTMLInputElement
        | null
      expect(input?.value).toBe('CNY')
    } finally {
      mounted.unmount()
    }
  })

  test('提供 fake AdminPorts 时五个视图均无未接通报错或空态兜底', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const mounted = await mount()
    try {
      const labels = [
        'admin.config.payment-channels.title',
        'admin.config.payment-products.title',
        'admin.config.payment-settings.title',
        'admin.config.payments.title',
        'admin.config.payment-reconciliations.title',
      ] as const
      for (const key of labels) {
        await switchView(mounted.host, zh[key])
        const text = mounted.host.textContent ?? ''
        expect(text).not.toContain(zh['admin.dialog.paymentChannel.unavailable'])
        expect(text).not.toContain(zh['admin.common.emptyTitle'])
      }
    } finally {
      mounted.unmount()
    }
  })
})
