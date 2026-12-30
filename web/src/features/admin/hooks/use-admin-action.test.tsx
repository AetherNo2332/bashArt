import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { FakeDevicePorts } from '@/foundation/device'
import type { AdminPorts } from '../model/ports'
import type {
  AdminPaymentOrderView,
  AdminRow,
  ConfigAction,
} from '../model/types'
import type { useAdminAction } from './use-admin-action'

/**
 * `use-admin-action` 窄测：intent 策略分发、日期校验、端口调用 + 下载、
 * 分类化错误透传、手动对账 / 查单 / 关单写轴、null / 异常回退、重复触发与卸载 abort。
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
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

type ActionApi = ReturnType<typeof useAdminAction>
type ReactModule = typeof import('react')

let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: typeof import('react-dom/client')['createRoot']
let DeviceProvider: typeof import('@/shared/device/device-context')['DeviceProvider']
let createFakeDevicePorts: typeof import('@/foundation/device')['createFakeDevicePorts']
let createUnavailableAdminPorts: typeof import('../api/unavailable-ports')['createUnavailableAdminPorts']
let useAdminActionHook: typeof useAdminAction

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ useAdminAction: useAdminActionHook } = await import('./use-admin-action'))
})

const RECONCILE_ACTION: ConfigAction = {
  key: 'runReconciliation',
  labelKey: 'admin.action.runReconciliation',
  variant: 'default',
  intent: 'runPaymentReconciliation',
}

const QUERY_ACTION: ConfigAction = {
  key: 'queryOrder',
  labelKey: 'admin.action.queryOrder',
  variant: 'outline',
  intent: 'queryPaymentOrder',
}

const CLOSE_ACTION: ConfigAction = {
  key: 'closeOrder',
  labelKey: 'admin.action.closeOrder',
  variant: 'danger',
  intent: 'closePaymentOrder',
}

const REFUND_ACTION: ConfigAction = {
  key: 'refundOrder',
  labelKey: 'admin.action.refund',
  variant: 'danger',
  intent: 'refundPaymentOrder',
}

const ORDER_EXPORT_ACTION: ConfigAction = {
  key: 'exportOrders',
  labelKey: 'admin.action.exportOrders',
  variant: 'outline',
  intent: 'exportPaymentOrders',
}

const EXPORT_CHANNELS_CONFIG_ACTION: ConfigAction = {
  key: 'export',
  labelKey: 'admin.action.export',
  variant: 'ghost',
  intent: 'exportChannelsConfig',
}

const IMPORT_CHANNELS_CONFIG_ACTION: ConfigAction = {
  key: 'import',
  labelKey: 'admin.action.import',
  variant: 'ghost',
  intent: 'importChannelsConfig',
}

const ARCHIVE_LOGICAL_MODEL_ACTION: ConfigAction = {
  key: 'archive',
  labelKey: 'admin.common.delete',
  variant: 'danger',
  intent: 'archiveLogicalModel',
}

const MODEL_ROW: AdminRow = {
  id: 'lm-1',
  code: 'gpt-x',
  name: 'GPT X',
  capability: 'chat',
  status: 'active',
  time: '2026-12-21T00:00:00Z',
}

const ORDER_ROW: AdminRow = {
  order: 'order-1',
  user: 'u1',
  amount: '1000 CNY',
  status: 'pending',
  time: '2026-12-18T00:00:00Z',
}

const ORDER_VIEW: AdminPaymentOrderView = {
  id: 'order-1',
  userId: 'u1',
  productId: 'credits-100',
  productName: '100 积分',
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
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

interface Harness {
  readonly api: ActionApi
  readonly device: FakeDevicePorts
  dispose: () => void
}

function mount(
  overrides: Partial<AdminPorts> = {},
  options: { now?: () => number; device?: FakeDevicePorts; onReload?: () => void } = {},
): Harness {
  const device = options.device ?? createFakeDevicePorts()
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    ...overrides,
  }
  let api: ActionApi | null = null
  function Probe() {
    api = useAdminActionHook(ports, { now: options.now, onReload: options.onReload })
    return createElement('div')
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  act(() => {
    root.render(createElement(DeviceProvider, { ports: device }, createElement(Probe)))
  })
  return {
    get api() {
      return api as ActionApi
    },
    device,
    dispose: () => {
      act(() => root.unmount())
      host.remove()
    },
  }
}

async function runAction(fn: () => void): Promise<void> {
  await act(async () => {
    fn()
    await Promise.resolve()
    await Promise.resolve()
    await Promise.resolve()
  })
}

const FIXED_NOW = () => new Date(2026, 11, 18, 10, 0, 0).getTime()

describe('useAdminAction', () => {
  test('未声明 intent 的动作不打开任何对话框', () => {
    const h = mount({}, { now: FIXED_NOW })
    try {
      act(() => h.api.triggerAction({ key: 'new', labelKey: 'admin.common.new' }))
      expect(h.api.dialog).toBeNull()
      expect(h.api.reconcileDialog).toBeNull()
      expect(h.api.orderDialog).toBeNull()
    } finally {
      h.dispose()
    }
  })

  test('直接导出失败同样透传分类明细，不落假文件', async () => {
    const h = mount(
      {
        exportPaymentOrdersCsv: async () => {
          throw { kind: 'forbidden', status: 403, code: 'payment.forbidden', message: 'denied' }
        },
      },
      { now: FIXED_NOW },
    )
    try {
      await runAction(() => h.api.triggerAction(ORDER_EXPORT_ACTION))
      expect(h.device.downloads).toEqual([])
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.export.notice.failed',
        detail: 'forbidden: denied',
      })
    } finally {
      h.dispose()
    }
  })

  test('重复触发直接导出会 abort 上一次在途请求，只保留最后一次结果', async () => {
    const first = deferred<Blob>()
    const second = deferred<Blob>()
    const signals: AbortSignal[] = []
    let call = 0
    const h = mount(
      {
        exportPaymentOrdersCsv: async (signal) => {
          if (signal) signals.push(signal)
          call += 1
          return call === 1 ? first.promise : second.promise
        },
      },
      { now: FIXED_NOW },
    )
    try {
      act(() => h.api.triggerAction(ORDER_EXPORT_ACTION))
      act(() => h.api.triggerAction(ORDER_EXPORT_ACTION))
      expect(signals).toHaveLength(2)
      expect(signals[0]?.aborted).toBe(true)
      expect(signals[1]?.aborted).toBe(false)

      await act(async () => {
        first.resolve(new Blob(['stale']))
        await first.promise
      })
      expect(h.device.downloads).toEqual([])

      await act(async () => {
        second.resolve(new Blob(['fresh']))
        await second.promise
      })
      expect(h.device.downloads).toHaveLength(1)
      expect(h.device.downloads[0]?.filename).toBe('payment-orders.csv')
    } finally {
      h.dispose()
    }
  })

  test('卸载时 abort 在途直接导出请求，不触发下载', async () => {
    const pending = deferred<Blob>()
    const signals: AbortSignal[] = []
    const h = mount(
      {
        exportPaymentOrdersCsv: async (signal) => {
          if (signal) signals.push(signal)
          return pending.promise
        },
      },
      { now: FIXED_NOW },
    )

    act(() => h.api.triggerAction(ORDER_EXPORT_ACTION))
    h.dispose()
    expect(signals[0]?.aborted).toBe(true)

    await act(async () => {
      pending.resolve(new Blob(['late']))
      await pending.promise
    })
    expect(h.device.downloads).toEqual([])
  })

  test('手动对账动作打开独立日期对话框（默认昨天），不会打开导出对话框', () => {
    const h = mount({}, { now: FIXED_NOW })
    try {
      act(() => h.api.triggerAction(RECONCILE_ACTION))
      expect(h.api.dialog).toBeNull()
      expect(h.api.reconcileDialog).toEqual({
        day: '2026-12-17',
        provider: '',
        dayError: null,
        submitting: false,
        error: null,
      })
    } finally {
      h.dispose()
    }
  })

  test('手动对账本地校验空 / 非法日期，不调用写端口', async () => {
    const calls: string[] = []
    const h = mount(
      {
        runPaymentReconciliation: async (day) => {
          calls.push(day)
          return {
            ok: true,
            report: { day, runId: 'run-1', checked: 0, mismatched: 0, provider: '', items: [] },
          }
        },
      },
      { now: FIXED_NOW },
    )
    try {
      act(() => h.api.triggerAction(RECONCILE_ACTION))
      act(() => h.api.setReconcileDay(''))
      await runAction(() => h.api.confirmReconcile())
      expect(h.api.reconcileDialog?.dayError).toBe('empty')
      expect(calls).toEqual([])

      act(() => h.api.setReconcileDay('2026-02-30'))
      await runAction(() => h.api.confirmReconcile())
      expect(h.api.reconcileDialog?.dayError).toBe('invalid')
      expect(calls).toEqual([])
    } finally {
      h.dispose()
    }
  })

  test('手动对账确认调用真实写端口：成功展示 ReconcileReport 摘要并刷新列表', async () => {
    const calls: Array<{ day: string; hasSignal: boolean }> = []
    let reloads = 0
    const h = mount(
      {
        runPaymentReconciliation: async (day, _provider, signal) => {
          calls.push({ day, hasSignal: signal !== undefined })
          return {
            ok: true,
            report: {
              day,
              runId: 'run-9',
              checked: 7,
              mismatched: 2,
              provider: '',
              items: ['mismatched|o1|amount', 'mismatched|o2|missing'],
            },
          }
        },
      },
      { now: FIXED_NOW, onReload: () => (reloads += 1) },
    )
    try {
      act(() => h.api.triggerAction(RECONCILE_ACTION))
      act(() => h.api.setReconcileDay('2026-12-16'))
      await runAction(() => h.api.confirmReconcile())
      expect(calls).toEqual([{ day: '2026-12-16', hasSignal: false }])
      expect(h.api.reconcileDialog).toBeNull()
      expect(h.api.notice).toEqual({
        tone: 'info',
        messageKey: 'admin.reconcile.notice.done',
        params: { day: '2026-12-16', checked: 7, mismatched: 2, items: 2 },
      })
      expect(reloads).toBe(1)
    } finally {
      h.dispose()
    }
  })

  test('手动对账携带 provider 透传写端口', async () => {
    const calls: Array<{ day: string; provider?: string }> = []
    const h = mount(
      {
        runPaymentReconciliation: async (day, provider) => {
          calls.push({ day, provider })
          return {
            ok: true,
            report: { day, runId: 'r', checked: 0, mismatched: 0, provider: provider ?? '', items: [] },
          }
        },
      },
      { now: FIXED_NOW },
    )
    try {
      act(() => h.api.triggerAction(RECONCILE_ACTION))
      act(() => h.api.setReconcileDay('2026-12-16'))
      act(() => h.api.setReconcileProvider('stripe'))
      await runAction(() => h.api.confirmReconcile())
      expect(calls).toEqual([{ day: '2026-12-16', provider: 'stripe' }])
    } finally {
      h.dispose()
    }
  })

  test('手动对账分类化失败：保留错误与分类明细，不伪造成功、不刷新列表', async () => {
    let reloads = 0
    const h = mount(
      {
        runPaymentReconciliation: async () => ({
          ok: false,
          kind: 'invalid',
          message: 'day out of range',
          status: 400,
          code: 'payment.invalid_request',
        }),
      },
      { now: FIXED_NOW, onReload: () => (reloads += 1) },
    )
    try {
      act(() => h.api.triggerAction(RECONCILE_ACTION))
      await runAction(() => h.api.confirmReconcile())
      expect(h.api.reconcileDialog).toMatchObject({
        submitting: false,
        error: 'invalid: day out of range',
      })
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.reconcile.notice.failed',
        detail: 'invalid: day out of range',
      })
      expect(reloads).toBe(0)
    } finally {
      h.dispose()
    }
  })

  test('查单动作：行内二次确认后调用真实端口，成功展示订单真实状态并刷新列表', async () => {
    const calls: string[] = []
    let reloads = 0
    const h = mount(
      {
        queryPaymentOrder: async (orderId) => {
          calls.push(orderId)
          return { ok: true, order: ORDER_VIEW }
        },
      },
      { onReload: () => (reloads += 1) },
    )
    try {
      act(() => h.api.triggerAction(QUERY_ACTION, ORDER_ROW))
      expect(h.api.orderDialog).toEqual({
        intent: 'queryPaymentOrder',
        row: ORDER_ROW,
        submitting: false,
        error: null,
        reason: '',
      })
      await runAction(() => h.api.confirmOrderAction())
      expect(calls).toEqual(['order-1'])
      expect(h.api.orderDialog).toBeNull()
      expect(h.api.notice).toEqual({
        tone: 'info',
        messageKey: 'admin.payment.notice.queryDone',
        params: { order: 'order-1', status: 'paid', paid: '1000 CNY' },
      })
      expect(reloads).toBe(1)
    } finally {
      h.dispose()
    }
  })

  test('关单动作：二次确认后调用真实端口，成功展示后端返回状态并刷新列表', async () => {
    const calls: string[] = []
    let reloads = 0
    const h = mount(
      {
        closePaymentOrder: async (orderId) => {
          calls.push(orderId)
          return {
            ok: true,
            order: { ...ORDER_VIEW, id: orderId, status: 'closed', paidCents: 0, stockReserved: false },
          }
        },
      },
      { onReload: () => (reloads += 1) },
    )
    try {
      act(() => h.api.triggerAction(CLOSE_ACTION, ORDER_ROW))
      expect(h.api.orderDialog).toMatchObject({
        intent: 'closePaymentOrder',
        row: ORDER_ROW,
        submitting: false,
        error: null,
      })
      await runAction(() => h.api.confirmOrderAction())
      expect(calls).toEqual(['order-1'])
      expect(h.api.orderDialog).toBeNull()
      expect(h.api.notice).toEqual({
        tone: 'info',
        messageKey: 'admin.payment.notice.closeDone',
        params: { order: 'order-1', status: 'closed' },
      })
      expect(reloads).toBe(1)
    } finally {
      h.dispose()
    }
  })

  test('退款动作：填写备注后二次确认，调用真实退款端口并刷新列表', async () => {
    const calls: Array<{ orderId: string; reason?: string }> = []
    let reloads = 0
    const h = mount(
      {
        refundPaymentOrder: async (orderId, reason) => {
          calls.push({ orderId, reason })
          return {
            ok: true,
            order: { ...ORDER_VIEW, id: orderId, status: 'refunded' },
          }
        },
      },
      { onReload: () => (reloads += 1) },
    )
    try {
      act(() => h.api.triggerAction(REFUND_ACTION, ORDER_ROW))
      expect(h.api.orderDialog).toMatchObject({
        intent: 'refundPaymentOrder',
        row: ORDER_ROW,
        submitting: false,
        reason: '',
      })
      act(() => h.api.setOrderReason('重复支付'))
      expect(h.api.orderDialog?.reason).toBe('重复支付')
      await runAction(() => h.api.confirmOrderAction())
      expect(calls).toEqual([{ orderId: 'order-1', reason: '重复支付' }])
      expect(h.api.orderDialog).toBeNull()
      expect(h.api.notice).toEqual({
        tone: 'info',
        messageKey: 'admin.payment.notice.refundDone',
        params: { order: 'order-1', status: 'refunded' },
      })
      expect(reloads).toBe(1)
    } finally {
      h.dispose()
    }
  })

  test('退款分类化失败：保留对话框错误与分类明细，不伪造成功、不刷新列表', async () => {
    const calls: Array<{ orderId: string; reason?: string }> = []
    let reloads = 0
    const h = mount(
      {
        refundPaymentOrder: async (orderId, reason) => {
          calls.push({ orderId, reason })
          return {
            ok: false,
            kind: 'conflict',
            message: 'illegal order transition',
            status: 409,
            code: 'payment.illegal_transition',
          }
        },
      },
      { onReload: () => (reloads += 1) },
    )
    try {
      act(() => h.api.triggerAction(REFUND_ACTION, ORDER_ROW))
      await runAction(() => h.api.confirmOrderAction())
      expect(calls).toEqual([{ orderId: 'order-1', reason: '' }])
      expect(h.api.orderDialog).toMatchObject({
        intent: 'refundPaymentOrder',
        submitting: false,
        error: 'conflict: illegal order transition',
      })
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.payment.notice.failed',
        detail: 'conflict: illegal order transition',
      })
      expect(reloads).toBe(0)
    } finally {
      h.dispose()
    }
  })

  test('关单分类化失败：保留对话框错误与分类明细，不伪造成功、不刷新列表', async () => {
    const calls: string[] = []
    let reloads = 0
    const h = mount(
      {
        closePaymentOrder: async (orderId) => {
          calls.push(orderId)
          return {
            ok: false,
            kind: 'conflict',
            message: 'illegal order transition',
            status: 409,
            code: 'payment.illegal_transition',
          }
        },
      },
      { onReload: () => (reloads += 1) },
    )
    try {
      act(() => h.api.triggerAction(CLOSE_ACTION, ORDER_ROW))
      await runAction(() => h.api.confirmOrderAction())
      expect(calls).toEqual(['order-1'])
      expect(h.api.orderDialog).toMatchObject({
        intent: 'closePaymentOrder',
        submitting: false,
        error: 'conflict: illegal order transition',
      })
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.payment.notice.failed',
        detail: 'conflict: illegal order transition',
      })
      expect(reloads).toBe(0)
    } finally {
      h.dispose()
    }
  })

  test('查单抛分类化错误（渠道不可用）：保留错误与分类明细，不伪造订单状态', async () => {
    const h = mount({
      queryPaymentOrder: async () => {
        throw {
          kind: 'unavailable',
          status: 502,
          code: 'payment.provider_unavailable',
          message: 'payment provider unavailable',
        }
      },
    })
    try {
      act(() => h.api.triggerAction(QUERY_ACTION, ORDER_ROW))
      await runAction(() => h.api.confirmOrderAction())
      expect(h.api.orderDialog).toMatchObject({
        intent: 'queryPaymentOrder',
        submitting: false,
        error: 'unavailable: payment provider unavailable',
      })
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.payment.notice.failed',
        detail: 'unavailable: payment provider unavailable',
      })
    } finally {
      h.dispose()
    }
  })

  test('公告/横幅编辑与关闭把行内 revision 作为 expected_revision 传给写端口', async () => {
    const calls: unknown[] = []
    let reloads = 0
    const h = mount(
      {
        updateAnnouncement: async (id, _input, expectedRevision) => {
          calls.push(['updateAnnouncement', id, expectedRevision])
          return { ok: true, key: id, revision: expectedRevision + 1 }
        },
        closeAnnouncement: async (id, expectedRevision) => {
          calls.push(['closeAnnouncement', id, expectedRevision])
          return { ok: true, key: id, revision: expectedRevision + 1 }
        },
        updateBanner: async (id, _input, expectedRevision) => {
          calls.push(['updateBanner', id, expectedRevision])
          return { ok: true, key: id, revision: expectedRevision + 1 }
        },
      },
      { onReload: () => (reloads += 1) },
    )
    const announcementRow: AdminRow = { id: 'a1', revision: 3, title: '公告' }
    const bannerRow: AdminRow = { id: 'b1', revision: 5, title: '横幅' }
    try {
      act(() =>
        h.api.triggerAction(
          { key: 'edit', labelKey: 'admin.common.edit', intent: 'editAnnouncement' },
          announcementRow,
        ),
      )
      await runAction(() =>
        h.api.submitAnnouncement({
          title: '新公告',
          content: '内容',
          imageResourceId: '',
          level: 'info',
          pinned: false,
        }),
      )
      expect(h.api.announcementDialog).toBeNull()

      act(() =>
        h.api.triggerAction(
          { key: 'close', labelKey: 'admin.common.close', intent: 'closeAnnouncement' },
          announcementRow,
        ),
      )
      await runAction(() => h.api.confirmRowAction())
      expect(h.api.confirmState).toBeNull()

      act(() =>
        h.api.triggerAction(
          { key: 'edit', labelKey: 'admin.common.edit', intent: 'editBanner' },
          bannerRow,
        ),
      )
      await runAction(() =>
        h.api.submitBanner({
          title: '新横幅',
          titleRuns: [],
          noticeType: 'notice',
          link: '',
          status: 'active',
          sortOrder: 0,
          startsAt: null,
          endsAt: null,
        }),
      )
      expect(h.api.bannerDialog).toBeNull()

      expect(calls).toEqual([
        ['updateAnnouncement', 'a1', 3],
        ['closeAnnouncement', 'a1', 3],
        ['updateBanner', 'b1', 5],
      ])
      expect(reloads).toBe(3)
    } finally {
      h.dispose()
    }
  })

  test('公告/横幅写冲突落 conflict 提示，不伪造成功、不刷新列表', async () => {
    let reloads = 0
    const conflict = { ok: false as const, kind: 'conflict', message: 'announcement revision is stale' }
    const h = mount(
      {
        updateAnnouncement: async () => conflict,
        closeAnnouncement: async () => conflict,
        updateBanner: async () => conflict,
      },
      { onReload: () => (reloads += 1) },
    )
    const announcementRow: AdminRow = { id: 'a1', revision: 1, title: '公告' }
    const bannerRow: AdminRow = { id: 'b1', revision: 1, title: '横幅' }
    try {
      act(() =>
        h.api.triggerAction(
          { key: 'edit', labelKey: 'admin.common.edit', intent: 'editAnnouncement' },
          announcementRow,
        ),
      )
      await runAction(() =>
        h.api.submitAnnouncement({
          title: '新公告',
          content: '内容',
          imageResourceId: '',
          level: 'info',
          pinned: false,
        }),
      )
      expect(h.api.announcementDialog).not.toBeNull()
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.action.notice.conflict',
      })

      act(() =>
        h.api.triggerAction(
          { key: 'close', labelKey: 'admin.common.close', intent: 'closeAnnouncement' },
          announcementRow,
        ),
      )
      await runAction(() => h.api.confirmRowAction())
      expect(h.api.confirmState).not.toBeNull()
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.action.notice.conflict',
      })

      act(() =>
        h.api.triggerAction(
          { key: 'edit', labelKey: 'admin.common.edit', intent: 'editBanner' },
          bannerRow,
        ),
      )
      await runAction(() =>
        h.api.submitBanner({
          title: '新横幅',
          titleRuns: [],
          noticeType: 'notice',
          link: '',
          status: 'active',
          sortOrder: 0,
          startsAt: null,
          endsAt: null,
        }),
      )
      expect(h.api.bannerDialog).not.toBeNull()
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.action.notice.conflict',
      })
      expect(reloads).toBe(0)
    } finally {
      h.dispose()
    }
  })

  test('渠道配置导出：真实 Blob 经设备端口下载 channels.json，成功落 info Notice', async () => {
    const blob = new Blob(['{"format":"bashart.system-channels"}'], { type: 'application/json' })
    const h = mount({ exportChannelsConfig: async () => blob })
    try {
      await runAction(() => h.api.triggerAction(EXPORT_CHANNELS_CONFIG_ACTION))
      expect(h.device.downloads).toEqual([
        { url: 'blob:fake-device/1', filename: 'channels.json' },
      ])
      expect(h.device.activeObjectUrls.size).toBe(0)
      expect(h.device.revokedObjectUrls).toEqual(['blob:fake-device/1'])
      expect(h.api.notice).toEqual({
        tone: 'info',
        messageKey: 'admin.channel.exportConfig.done',
      })
    } finally {
      h.dispose()
    }
  })

  test('渠道配置导出：端口返回 null / 抛异常落不可用提示，不落假文件', async () => {
    for (const override of [
      { exportChannelsConfig: async () => null },
      {
        exportChannelsConfig: async () => {
          throw new Error('offline')
        },
      },
    ]) {
      const h = mount(override)
      try {
        await runAction(() => h.api.triggerAction(EXPORT_CHANNELS_CONFIG_ACTION))
        expect(h.device.downloads).toEqual([])
        expect(h.api.notice).toEqual({
          tone: 'warning',
          messageKey: 'admin.channel.exportConfig.unavailable',
        })
      } finally {
        h.dispose()
      }
    }
  })

  test('渠道配置导入：intent 只清 Notice，文件由 importChannelsConfigFile 交给端口', async () => {
    let reloads = 0
    const h = mount(
      {
        importChannelsConfig: async () => ({
          ok: true,
          created: ['c1'],
          updated: ['c2'],
          savedModels: 3,
          savedTiers: 2,
          errors: [],
        }),
      },
      { onReload: () => (reloads += 1) },
    )
    const file = new win.File(['{}'], 'channels.json', { type: 'application/json' }) as unknown as File
    try {
      act(() => h.api.triggerAction(IMPORT_CHANNELS_CONFIG_ACTION))
      expect(h.api.notice).toBeNull()
      await runAction(() => h.api.importChannelsConfigFile(file))
      expect(h.api.notice).toEqual({
        tone: 'info',
        messageKey: 'admin.channel.importConfig.done',
        params: { created: 1, updated: 1, models: 3, tiers: 2, failed: 0 },
      })
      expect(reloads).toBe(1)
    } finally {
      h.dispose()
    }
  })

  test('渠道配置导入：部分成功落 warning（含失败计数），失败 / 异常保留真实明细不刷新', async () => {
    let reloads = 0
    const h = mount(
      {
        importChannelsConfig: async (file) => {
          if (file.name === 'partial.json') {
            return {
              ok: true,
              created: [],
              updated: ['c1'],
              savedModels: 0,
              savedTiers: 1,
              errors: ['skip: bad channel', 'channel c model m: prices must be non-negative'],
            }
          }
          if (file.name === 'failed.json') {
            return { ok: false, kind: 'invalid_format', message: 'bad format' }
          }
          throw new Error('offline')
        },
      },
      { onReload: () => (reloads += 1) },
    )
    try {
      await runAction(() =>
        h.api.importChannelsConfigFile(
          new win.File(['{}'], 'partial.json', { type: 'application/json' }) as unknown as File,
        ),
      )
      expect(h.api.notice).toEqual({
        tone: 'warning',
        messageKey: 'admin.channel.importConfig.partial',
        params: { created: 0, updated: 1, models: 0, tiers: 1, failed: 2 },
        details: ['skip: bad channel', 'channel c model m: prices must be non-negative'],
      })
      expect(reloads).toBe(1)

      await runAction(() =>
        h.api.importChannelsConfigFile(
          new win.File(['{}'], 'failed.json', { type: 'application/json' }) as unknown as File,
        ),
      )
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.channel.importConfig.failed',
        detail: 'bad format',
      })
      expect(reloads).toBe(1)

      await runAction(() =>
        h.api.importChannelsConfigFile(
          new win.File(['{}'], 'throws.json', { type: 'application/json' }) as unknown as File,
        ),
      )
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.channel.importConfig.failed',
        detail: 'offline',
      })
      expect(reloads).toBe(1)
    } finally {
      h.dispose()
    }
  })

  test('归档逻辑模型：确认后调 archive 端口，成功落 archived 提示并刷新', async () => {
    const calls: string[] = []
    let reloads = 0
    const h = mount(
      {
        archiveLogicalModel: async (id) => {
          calls.push(id)
          return { ok: true, key: id, revision: null }
        },
      },
      { onReload: () => (reloads += 1) },
    )
    try {
      act(() => h.api.triggerAction(ARCHIVE_LOGICAL_MODEL_ACTION, MODEL_ROW))
      expect(h.api.confirmState?.intent).toBe('archiveLogicalModel')
      await runAction(() => h.api.confirmRowAction())
      expect(calls).toEqual(['lm-1'])
      expect(h.api.confirmState).toBeNull()
      expect(h.api.notice).toEqual({
        tone: 'info',
        messageKey: 'admin.logicalModel.notice.archived',
      })
      expect(reloads).toBe(1)
    } finally {
      h.dispose()
    }
  })
})
