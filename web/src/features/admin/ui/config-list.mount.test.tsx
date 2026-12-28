import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { FakeDevicePorts } from '@/foundation/device'
import type { AdminPorts } from '../model/ports'
import type { AdminConfigData } from '../hooks/use-admin-data'
import type {
  AdminConfig,
  AdminPaymentOrderView,
  AdminPaymentReconciliationItemQuery,
} from '../model/types'

/**
 * 声明驱动列表挂载回归：动作按 `intent` 绑定（缺 intent 禁用）、导出对话框与日期校验、
 * 确认后端口调用 + 设备下载、null 回退 Notice、payment-reconciliations 配置列渲染。
 */

const win = new Window({ url: 'http://localhost:5274/admin/payments' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.DocumentFragment = win.DocumentFragment
scope.SVGElement = win.SVGElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
// Radix 内部经 EventTarget.prototype 取原生监听；对齐到 happy-dom，避免 Select 弹层 aria-hidden 报错。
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
  disconnect() {}
  unobserve() {}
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
let DeviceProvider: typeof import('@/shared/device/device-context')['DeviceProvider']
let createFakeDevicePorts: typeof import('@/foundation/device')['createFakeDevicePorts']
let createUnavailableAdminPorts: typeof import('../api/unavailable-ports')['createUnavailableAdminPorts']
let ConfigList: typeof import('./config-list')['ConfigList']
let configById: typeof import('../model/route')['configById']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ ConfigList } = await import('./config-list'))
  ;({ configById } = await import('../model/route'))
})

const FIXED_NOW = () => new Date(2026, 11, 18, 10, 0, 0).getTime()

const READY_DATA: AdminConfigData = { status: 'ready', rows: [], record: null, overview: null, page: 1, total: 0 }

async function mount(
  config: AdminConfig,
  overrides: Partial<AdminPorts> = {},
  options: { device?: FakeDevicePorts; data?: AdminConfigData } = {},
) {
  const device = options.device ?? createFakeDevicePorts()
  const ports: AdminPorts = { ...createUnavailableAdminPorts(), ...overrides }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(ConfigList, {
    config,
    data: options.data ?? READY_DATA,
    ports,
    now: FIXED_NOW,
    reload: () => undefined,
  })
  await _act(async () => {
    root.render(_createElement(DeviceProvider, { ports: device }, element))
  })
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
  return {
    device,
    click,
    setInputValue,
    buttonByText: (text: string) =>
      Array.from(win.document.querySelectorAll('button')).find(
        (button) => button.textContent?.trim() === text,
      ) as HTMLButtonElement | undefined,
    dialog: () => win.document.querySelector('[role="dialog"]') as HTMLElement | null,
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

async function loadMessages() {
  return (await import('../messages/zh-CN')).default
}

function interpolate(template: string, params: Record<string, string | number>): string {
  return template.replace(/\{([a-zA-Z0-9_]+)\}/g, (whole, name: string) =>
    name in params ? String(params[name]) : whole,
  )
}

const PENDING_ORDER_ROW = {
  order: 'order-1',
  user: 'u1',
  amount: '1000 CNY',
  status: 'pending',
  time: '2026-12-18T00:00:00Z',
}

const PAID_ORDER_ROW = {
  order: 'order-2',
  user: 'u1',
  amount: '1000 CNY',
  status: 'paid',
  time: '2026-12-18T00:00:00Z',
  refundedAt: '',
  refundedBy: '',
  refundReason: '',
}

const PAID_ORDER_VIEW: AdminPaymentOrderView = {
  id: 'order-2',
  userId: 'u1',
  productId: 'credits-100',
  productName: '积分包',
  provider: 'testpay',
  providerOrderId: 'po-1',
  tradeNo: 'trade-1',
  amountCents: 1000,
  paidCents: 1000,
  currency: 'CNY',
  status: 'refunded',
  creditedMicrocredits: 100000000,
  stockReserved: false,
  idempotencyKey: 'idem-1',
  payUrl: '',
  createdAt: '2026-12-18T00:00:00Z',
  updatedAt: '2026-12-18T00:01:00Z',
  paidAt: '2026-12-18T00:01:00Z',
  creditedAt: '2026-12-18T00:02:00Z',
  refundedAt: '2026-12-18T00:05:00Z',
  refundedBy: 'admin-1',
  refundReason: '重复支付',
}

describe('ConfigList 声明驱动动作', () => {
  test('未声明 intent 的存量动作保持禁用，点击不打开对话框', async () => {
    const zh = await loadMessages()
    const view = await mount(configById('users')!)
    try {
      const button = view.buttonByText(zh['admin.common.new'])
      expect(button).toBeDefined()
      expect(button?.disabled).toBe(true)
      await view.click(button)
      expect(view.dialog()).toBeNull()
    } finally {
      await view.cleanup()
    }
  })

  test('payment-reconciliations 按声明渲染列与行，含导出动作与明细入口', async () => {
    const zh = await loadMessages()
    const view = await mount(
      configById('payment-reconciliations')!,
      {},
      {
        data: {
          status: 'ready',
          rows: [
            { day: '2026-12-17', checked: 12, mismatched: 1, status: 'done', time: '2026-12-18T01:00:00Z' },
          ],
          record: null,
          overview: null,
          page: 1,
          total: 1,
        },
      },
    )
    try {
      const headers = Array.from(win.document.querySelectorAll('thead th')).map((th) =>
        th.textContent?.trim(),
      )
      expect(headers).toEqual([
        zh['admin.column.day'],
        zh['admin.column.checked'],
        zh['admin.column.mismatched'],
        zh['admin.column.status'],
        zh['admin.column.time'],
        '',
      ])
      const cells = Array.from(win.document.querySelectorAll('tbody td')).map((td) =>
        td.textContent?.trim(),
      )
      expect(cells[0]).toBe('2026-12-17')
      expect(cells[1]).toBe('12')
      expect(cells[2]).toBe('1')
      expect(cells[5]).toBe(zh['admin.detail.view'])
      expect(win.document.querySelector('tbody tr')?.classList.contains('h-11')).toBe(true)
      // 顶部执行手动对账 + 导出批次 CSV + 行内明细入口三个按钮。
      expect(win.document.querySelectorAll('button')).toHaveLength(3)
    } finally {
      await view.cleanup()
    }
  })

  test('payment-reconciliations：明细抽屉结果筛选下拉按值透传查询，切换筛选触发重读', async () => {
    const zh = await loadMessages()
    const itemCalls: Array<[string, AdminPaymentReconciliationItemQuery | undefined]> = []
    const view = await mount(
      configById('payment-reconciliations')!,
      {
        listPaymentReconciliationItems: async (runId, query) => {
          itemCalls.push([runId, query])
          return {
            rows: [
              {
                order: 'o1',
                kind: 'amount_mismatch',
                reference: 'it-1',
                time: '2026-12-18T01:00:00Z',
                memo: '金额不一致',
              },
            ],
            total: 1,
            page: 1,
          }
        },
      },
      {
        data: {
          status: 'ready',
          rows: [
            { id: 'run-1', day: '2026-12-17', checked: 12, mismatched: 1, status: 'done', time: '2026-12-18T01:00:00Z' },
          ],
          record: null,
          overview: null,
          page: 1,
          total: 1,
        },
      },
    )
    try {
      const openDrawer = view.buttonByText(zh['admin.detail.view'])
      expect(openDrawer).toBeDefined()
      await view.click(openDrawer!)
      await _act(async () => undefined)
      // 首次加载不带结果筛选（undefined 不下发 result）。
      expect(itemCalls).toEqual([['run-1', undefined]])

      const trigger = win.document.querySelector(
        `button[aria-label="${zh['admin.reconciliation.result.filterLabel']}"]`,
      ) as HTMLButtonElement | null
      expect(trigger).not.toBeNull()
      await view.click(trigger!)
      await _act(async () => undefined)

      const option = Array.from(win.document.querySelectorAll('[role="option"]')).find(
        (el) => el.textContent?.trim() === zh['admin.reconciliation.result.amountMismatch'],
      ) as HTMLElement | undefined
      expect(option).toBeDefined()
      await view.click(option!)
      await _act(async () => undefined)

      expect(itemCalls).toEqual([
        ['run-1', undefined],
        ['run-1', { result: 'amount_mismatch' }],
      ])
    } finally {
      await view.cleanup()
    }
  })

  test('payments：查单行内动作二次确认后调用真实端口并展示订单状态', async () => {
    const zh = await loadMessages()
    const calls: string[] = []
    const view = await mount(
      configById('payments')!,
      {
        queryPaymentOrder: async (orderId) => {
          calls.push(orderId)
          return {
            ok: true,
            order: {
              id: orderId,
              userId: 'u1',
              productId: 'credits-100',
              productName: '积分包',
              provider: 'testpay',
              providerOrderId: 'po-1',
              tradeNo: 'trade-1',
              amountCents: 1000,
              paidCents: 1000,
              currency: 'CNY',
              status: 'paid',
              creditedMicrocredits: 100000000,
              stockReserved: false,
              idempotencyKey: 'idem-1',
              payUrl: '',
              createdAt: '2026-12-18T00:00:00Z',
              updatedAt: '2026-12-18T00:01:00Z',
              paidAt: '2026-12-18T00:01:00Z',
              creditedAt: '2026-12-18T00:02:00Z',
              refundedAt: '',
              refundedBy: '',
              refundReason: '',
            },
          }
        },
      },
      {
        data: {
          status: 'ready',
          rows: [PENDING_ORDER_ROW],
          record: null,
          overview: null,
          page: 1,
          total: 1,
        },
      },
    )
    try {
      const trigger = view.buttonByText(zh['admin.action.queryOrder'])
      expect(trigger).toBeDefined()
      expect(trigger?.disabled).toBe(false)
      await view.click(trigger)
      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      expect(dialog!.textContent).toContain(zh['admin.payment.query.confirmTitle'])
      expect(dialog!.textContent).toContain(zh['admin.payment.query.confirmBody'])
      expect((dialog!.querySelector('input') as HTMLInputElement).value).toBe('order-1')

      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)
      expect(calls).toEqual(['order-1'])
      expect(view.dialog()).toBeNull()
      expect(win.document.body.textContent).toContain(
        interpolate(zh['admin.payment.notice.queryDone'], {
          order: 'order-1',
          status: 'paid',
          paid: '1000 CNY',
        }),
      )
    } finally {
      await view.cleanup()
    }
  })

  test('payments：关单行内动作必须二次确认（danger），确认后调用真实端口并展示真实状态', async () => {
    const zh = await loadMessages()
    const calls: string[] = []
    const view = await mount(
      configById('payments')!,
      {
        closePaymentOrder: async (orderId) => {
          calls.push(orderId)
          return {
            ok: true,
            order: {
              id: orderId,
              userId: 'u1',
              productId: 'credits-100',
              productName: '积分包',
              provider: 'testpay',
              providerOrderId: 'po-1',
              tradeNo: '',
              amountCents: 1000,
              paidCents: 0,
              currency: 'CNY',
              status: 'closed',
              creditedMicrocredits: 0,
              stockReserved: false,
              idempotencyKey: 'idem-1',
              payUrl: '',
              createdAt: '2026-12-18T00:00:00Z',
              updatedAt: '2026-12-18T00:01:00Z',
              paidAt: '',
              creditedAt: '',
              refundedAt: '',
              refundedBy: '',
              refundReason: '',
            },
          }
        },
      },
      {
        data: {
          status: 'ready',
          rows: [PENDING_ORDER_ROW],
          record: null,
          overview: null,
          page: 1,
          total: 1,
        },
      },
    )
    try {
      await view.click(view.buttonByText(zh['admin.action.closeOrder']))
      // 仅打开确认弹窗时不得调用写端口。
      expect(calls).toEqual([])
      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      expect(dialog!.textContent).toContain(zh['admin.payment.close.confirmTitle'])
      expect(dialog!.textContent).toContain(zh['admin.payment.close.confirmBody'])
      // 取消不触发关单。
      const buttons = Array.from(dialog!.querySelectorAll('button'))
      const cancel = buttons[0] as HTMLButtonElement
      await view.click(cancel)
      expect(calls).toEqual([])
      expect(view.dialog()).toBeNull()

      await view.click(view.buttonByText(zh['admin.action.closeOrder']))
      const confirm = Array.from(view.dialog()!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)
      expect(calls).toEqual(['order-1'])
      expect(view.dialog()).toBeNull()
      expect(win.document.body.textContent).toContain(
        interpolate(zh['admin.payment.notice.closeDone'], {
          order: 'order-1',
          status: 'closed',
        }),
      )
    } finally {
      await view.cleanup()
    }
  })

  test('payments：关单分类化失败保留对话框错误与 Notice 明细，不伪造成功', async () => {
    const zh = await loadMessages()
    const view = await mount(
      configById('payments')!,
      {
        closePaymentOrder: async () => ({
          ok: false,
          kind: 'conflict',
          message: 'illegal order transition',
          status: 409,
          code: 'payment.illegal_transition',
        }),
      },
      {
        data: {
          status: 'ready',
          rows: [PENDING_ORDER_ROW],
          record: null,
          overview: null,
          page: 1,
          total: 1,
        },
      },
    )
    try {
      await view.click(view.buttonByText(zh['admin.action.closeOrder']))
      const confirm = Array.from(view.dialog()!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)
      expect(view.dialog()).not.toBeNull()
      expect(view.dialog()!.textContent).toContain('conflict: illegal order transition')
      expect(win.document.body.textContent).toContain(zh['admin.payment.notice.failed'])
      expect(win.document.body.textContent).toContain('conflict: illegal order transition')
      expect(win.document.body.textContent).not.toContain(zh['admin.payment.notice.closeDone'].split('{')[0])
    } finally {
      await view.cleanup()
    }
  })

  test('payments：退款动作仅对可退款状态展示；退款弹窗带可选备注输入并提交', async () => {
    const zh = await loadMessages()

    // 非可退款状态（pending）不展示退款按钮。
    const pendingView = await mount(
      configById('payments')!,
      {},
      { data: { status: 'ready', rows: [PENDING_ORDER_ROW], record: null, overview: null, page: 1, total: 1 } },
    )
    expect(pendingView.buttonByText(zh['admin.action.refund'])).toBeUndefined()
    await pendingView.cleanup()

    const calls: Array<[string, string | undefined]> = []
    const paidView = await mount(
      configById('payments')!,
      {
        refundPaymentOrder: async (orderId, reason) => {
          calls.push([orderId, reason])
          return { ok: true, order: PAID_ORDER_VIEW }
        },
      },
      { data: { status: 'ready', rows: [PAID_ORDER_ROW], record: null, overview: null, page: 1, total: 1 } },
    )
    try {
      const refundBtn = paidView.buttonByText(zh['admin.action.refund'])
      expect(refundBtn).toBeDefined()
      expect(refundBtn?.disabled).toBe(false)
      await paidView.click(refundBtn)

      const dialog = paidView.dialog()
      expect(dialog).not.toBeNull()
      expect(dialog!.textContent).toContain(zh['admin.payment.refund.confirmTitle'])
      const reasonInput = dialog!.querySelector('#admin-payment-refund-reason') as HTMLInputElement
      expect(reasonInput).not.toBeNull()
      await paidView.setInputValue(reasonInput, '重复支付')

      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await paidView.click(confirm)
      await _act(async () => undefined)

      expect(calls).toEqual([['order-2', '重复支付']])
      expect(paidView.dialog()).toBeNull()
    } finally {
      await paidView.cleanup()
    }
  })

  test('redemption-codes：批次禁用二次确认后携带备注调用禁用端口并落成功 Notice', async () => {
    const zh = await loadMessages()
    const calls: Array<[string, string | undefined]> = []
    const view = await mount(
      configById('redemption-codes')!,
      {
        disableRedemptionBatch: async (batchId, note) => {
          calls.push([batchId, note])
          return { ok: true, key: 'batch-1', revision: null }
        },
      },
      {
        data: {
          status: 'ready',
          rows: [{ code: 'batch-1', status: 'active', amount: '1000', expiresAt: '' }],
          record: null,
          overview: null,
          page: 1,
          total: 1,
        },
      },
    )
    try {
      const trigger = view.buttonByText(zh['admin.action.disable'])
      expect(trigger).toBeDefined()
      await view.click(trigger)
      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      expect(dialog!.textContent).toContain(zh['admin.redeem.confirm.title'])
      expect(dialog!.textContent).toContain(zh['admin.redeem.confirm.body'])
      const noteInput = dialog!.querySelector('input') as HTMLInputElement
      expect(noteInput.placeholder).toBe(zh['admin.redeem.confirm.notePlaceholder'])
      await view.setInputValue(noteInput, '过期停用')

      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)
      expect(calls).toEqual([['batch-1', '过期停用']])
      expect(view.dialog()).toBeNull()
      expect(win.document.body.textContent).toContain(zh['admin.redeem.notice.disabled'])
    } finally {
      await view.cleanup()
    }
  })

  test('payment-reconciliations：执行手动对账确认后调用写端口、展示真实摘要并刷新', async () => {
    const zh = await loadMessages()
    const calls: string[] = []
    const view = await mount(
      configById('payment-reconciliations')!,
      {
        runPaymentReconciliation: async (day) => {
          calls.push(day)
          return {
            ok: true,
            report: {
              day,
              runId: 'run-7',
              checked: 4,
              mismatched: 1,
              provider: 'testpay',
              items: ['mismatched|o1|amount', 'mismatched|o2|missing'],
            },
          }
        },
      },
    )
    try {
      await view.click(view.buttonByText(zh['admin.action.runReconciliation']))
      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      expect(dialog!.textContent).toContain(zh['admin.reconcile.title'])
      expect(dialog!.textContent).toContain(zh['admin.reconcile.description'])
      const input = dialog!.querySelector('input') as HTMLInputElement
      expect(input.value).toBe('2026-12-17')
      await view.setInputValue(input, '2026-12-16')
      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)
      expect(calls).toEqual(['2026-12-16'])
      expect(view.dialog()).toBeNull()
      expect(win.document.body.textContent).toContain(
        interpolate(zh['admin.reconcile.notice.done'], {
          day: '2026-12-16',
          checked: 4,
          mismatched: 1,
          items: 2,
        }),
      )
      // 手动对账不触发 CSV 下载。
      expect(view.device.downloads).toEqual([])
    } finally {
      await view.cleanup()
    }
  })

  test('models：moveUp / moveDown 只在同渠道行内交换并带该渠道完整 id 集合调 reorderChannelModels', async () => {
    const zh = await loadMessages()
    // `models` 配置对象已随 B 组收敛从注册表移除；此处以等价局部声明继续守住
    // ConfigList 的同渠道重排不变量，不在生产注册表复活该独立路由。
    const modelReorderConfig: AdminConfig = {
      id: 'models',
      group: 'B',
      route: '/admin/models',
      titleKey: 'admin.config.channels.title',
      descriptionKey: 'admin.config.channels.description',
      kind: 'list',
      port: 'listModels',
      rowActions: [
        { key: 'moveUp', labelKey: 'admin.action.moveUp', variant: 'ghost', intent: 'reorderChannelUp' },
        { key: 'moveDown', labelKey: 'admin.action.moveDown', variant: 'ghost', intent: 'reorderChannelDown' },
        { key: 'toggle', labelKey: 'admin.action.disable', variant: 'outline', intent: 'toggleChannelModel' },
        { key: 'probe', labelKey: 'admin.action.probe', variant: 'outline', intent: 'probeChannelModel' },
        { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editChannelModel' },
        { key: 'delete', labelKey: 'admin.common.delete', variant: 'danger', intent: 'deleteChannelModel' },
      ],
    }
    const calls: Array<{ channelId: string; ids: string[] }> = []
    // 跨渠道快照按渠道分组：c1 的 m1/m2 后跟 c2 的 m3/m4。后端重排要求 ids 恰为该渠道全部模型。
    const models = [
      {
        id: 'm1', channelId: 'c1', name: 'Model 1', protocol: 'openai', scope: 'chat',
        status: true, time: '2026-12-20T00:00:00Z',
      },
      {
        id: 'm2', channelId: 'c1', name: 'Model 2', protocol: 'openai', scope: 'chat',
        status: true, time: '2026-12-20T01:00:00Z',
      },
      {
        id: 'm3', channelId: 'c2', name: 'Model 3', protocol: 'openai', scope: 'chat',
        status: true, time: '2026-12-20T02:00:00Z',
      },
      {
        id: 'm4', channelId: 'c2', name: 'Model 4', protocol: 'openai', scope: 'chat',
        status: true, time: '2026-12-20T03:00:00Z',
      },
    ]
    const view = await mount(
      modelReorderConfig,
      {
        reorderChannelModels: async (channelId, ids) => {
          calls.push({ channelId, ids })
          return { ok: true, key: ids[0] ?? '', revision: 2 }
        },
      },
      {
        data: {
          status: 'ready', rows: models, record: null, overview: null, page: 1, total: 4,
        },
      },
    )
    try {
      const rowButtons = (index: number) =>
        Array.from(win.document.querySelectorAll('tbody tr')[index]!.querySelectorAll('button'))
      const firstRowButtons = rowButtons(0)
      // 行内动作文案按声明取（仅启停按状态切换），不再把排序 / 探测误显示为“启用”。
      expect(firstRowButtons.map((button) => button.textContent?.trim())).toEqual([
        zh['admin.action.moveUp'],
        zh['admin.action.moveDown'],
        zh['admin.action.disable'],
        zh['admin.action.probe'],
        zh['admin.common.edit'],
        zh['admin.common.delete'],
      ])

      // c1 首行上移越界：不调用端口。
      await view.click(firstRowButtons[0])
      await _act(async () => undefined)
      expect(calls).toEqual([])

      // c1 首行下移：只交换 c1 的 m1/m2，不带入 c2 的模型。
      await view.click(firstRowButtons[1])
      await _act(async () => undefined)
      expect(calls).toEqual([{ channelId: 'c1', ids: ['m2', 'm1'] }])

      // c1 末行再下移越界：不能跨渠道与 c2 的 m3 交换。
      await view.click(rowButtons(1)[1])
      await _act(async () => undefined)
      expect(calls).toEqual([{ channelId: 'c1', ids: ['m2', 'm1'] }])

      // c2 首行下移：只交换 c2 的 m3/m4。
      await view.click(rowButtons(2)[1])
      await _act(async () => undefined)
      expect(calls).toEqual([
        { channelId: 'c1', ids: ['m2', 'm1'] },
        { channelId: 'c2', ids: ['m4', 'm3'] },
      ])
      expect(win.document.body.textContent).toContain(zh['admin.channel.reorder.done'])
    } finally {
      await view.cleanup()
    }
  })

  test('payment-reconciliations：手动对账失败保留对话框与真实分类错误', async () => {
    const zh = await loadMessages()
    const view = await mount(configById('payment-reconciliations')!, {
      runPaymentReconciliation: async () => ({
        ok: false,
        kind: 'forbidden',
        message: 'administrator authorization is required',
        status: 403,
        code: 'payment.forbidden',
      }),
    })
    try {
      await view.click(view.buttonByText(zh['admin.action.runReconciliation']))
      const confirm = Array.from(view.dialog()!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)
      expect(view.dialog()).not.toBeNull()
      expect(view.dialog()!.textContent).toContain('forbidden: administrator authorization is required')
      expect(win.document.body.textContent).toContain(zh['admin.reconcile.notice.failed'])
      expect(win.document.body.textContent).toContain('forbidden: administrator authorization is required')
    } finally {
      await view.cleanup()
    }
  })

  test('channels：导入按钮触发隐藏文件选择器，选中文件后调用导入端口', async () => {
    const zh = await loadMessages()
    const calls: File[] = []
    const picked = new win.File(['{}'], 'channels.json', { type: 'application/json' }) as unknown as File
    const view = await mount(configById('channels')!, {
      importChannelsConfig: async (file) => {
        calls.push(file)
        return { ok: true, created: [], updated: [], savedModels: 0, savedTiers: 0, errors: [] }
      },
    })
    try {
      const importButton = view.buttonByText(zh['admin.action.import'])
      expect(importButton).toBeDefined()
      expect(importButton?.disabled).toBe(false)
      const exportButton = view.buttonByText(zh['admin.action.export'])
      expect(exportButton?.disabled).toBe(false)

      const input = win.document.querySelector('input[type="file"]') as unknown as HTMLInputElement
      expect(input).not.toBeNull()
      expect(input.accept).toBe('application/json,.json')
      Object.defineProperty(input, 'files', { value: [picked], configurable: true })
      await _act(async () => {
        input.dispatchEvent(new win.Event('change', { bubbles: true }) as unknown as Event)
      })
      expect(calls).toEqual([picked])
      // 清空 value，允许重复选择同一文件。
      expect(input.value).toBe('')
    } finally {
      await view.cleanup()
    }
  })

  test('channels：导入部分失败时逐条渲染后端定位原因，失败时展示具体原因', async () => {
    const zh = await loadMessages()
    const partial = new win.File(['{}'], 'partial.json', { type: 'application/json' }) as unknown as File
    const failed = new win.File(['{}'], 'failed.json', { type: 'application/json' }) as unknown as File
    const view = await mount(configById('channels')!, {
      importChannelsConfig: async (file) =>
        file.name === 'partial.json'
          ? {
              ok: true,
              created: ['good'],
              updated: [],
              savedModels: 1,
              savedTiers: 0,
              errors: ['channel bad: unsafe baseUrl', 'channel good model m1 tier 0: bad selector'],
            }
          : { ok: false, kind: 'invalid', message: 'missing channels array (not a channel export file)' },
    })
    try {
      const input = win.document.querySelector('input[type="file"]') as unknown as HTMLInputElement
      Object.defineProperty(input, 'files', { value: [partial], configurable: true })
      await _act(async () => {
        input.dispatchEvent(new win.Event('change', { bubbles: true }) as unknown as Event)
      })
      const notice = win.document.querySelector('[role="status"]')
      expect(notice?.textContent).toContain(
        interpolate(zh['admin.channel.importConfig.partial'], {
          created: 1,
          updated: 0,
          failed: 2,
        }),
      )
      const items = Array.from(notice?.querySelectorAll('li') ?? []).map((li) => li.textContent)
      expect(items).toEqual(['channel bad: unsafe baseUrl', 'channel good model m1 tier 0: bad selector'])

      Object.defineProperty(input, 'files', { value: [failed], configurable: true })
      await _act(async () => {
        input.dispatchEvent(new win.Event('change', { bubbles: true }) as unknown as Event)
      })
      expect(win.document.body.textContent).toContain(
        'missing channels array (not a channel export file)',
      )
    } finally {
      await view.cleanup()
    }
  })
})
