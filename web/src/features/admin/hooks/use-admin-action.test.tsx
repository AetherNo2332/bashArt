import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { FakeDevicePorts } from '@/foundation/device'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'
import type { AdminPorts } from '../model/ports'
import type {
  AdminPaymentOrderView,
  AdminRow,
  ConfigAction,
  LogicalModelDetailView,
  LogicalModelDraft,
  LogicalRouteDraft,
} from '../model/types'
import type { useAdminAction } from './use-admin-action'

/**
 * `use-admin-action` 窄测：intent 策略分发、日期校验、端口调用 + 下载、
 * 分类化错误透传、手动对账 / 查单 / 关单写轴、null / 异常回退、重复确认与卸载 abort。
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
let capabilityOfFn: typeof import('./use-admin-action')['capabilityOf']

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ useAdminAction: useAdminActionHook, capabilityOf: capabilityOfFn } = await import('./use-admin-action'))
})

const EXPORT_ACTION: ConfigAction = {
  key: 'exportReconciliation',
  labelKey: 'admin.action.exportReconciliation',
  variant: 'outline',
  intent: 'exportPaymentReconciliation',
}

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

const CREATE_LOGICAL_MODEL_ACTION: ConfigAction = {
  key: 'new',
  labelKey: 'admin.common.new',
  variant: 'default',
  intent: 'createLogicalModel',
}

const PUBLISH_LOGICAL_REVISION_ACTION: ConfigAction = {
  key: 'publish',
  labelKey: 'admin.logicalModel.action.publish',
  variant: 'outline',
  intent: 'publishLogicalRevision',
}

const MANAGE_LOGICAL_ROUTES_ACTION: ConfigAction = {
  key: 'routes',
  labelKey: 'admin.logicalModel.action.routes',
  variant: 'ghost',
  intent: 'manageLogicalRoutes',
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

const MODEL_DETAIL: LogicalModelDetailView = {
  model: {
    id: 'lm-1',
    code: 'gpt-x',
    name: 'GPT X',
    icon: '',
    description: '',
    capability: 'chat',
    enabled: true,
    sortOrder: 0,
    pricePolicy: 'per_token',
    billingMode: 'per_call',
    unitPriceMicrocredits: 0,
    inputPriceMicrocredits: 0,
    outputPriceMicrocredits: 0,
    cachedPriceMicrocredits: 0,
    cacheWritePriceMicrocredits: 0,
    revisionSequence: 2,
    activeRevisionId: 'rev-1',
    updatedAt: '2026-12-21T00:00:00Z',
  },
  revision: {
    id: 'rev-1',
    version: 2,
    capabilitySpecJson: '{}',
    defaultOptionsJson: '{}',
  },
  routes: [],
  priceSkus: [],
}

const MODEL_DRAFT: LogicalModelDraft = {
  code: 'gpt-x',
  name: 'GPT X',
  icon: '',
  description: '',
  capability: 'chat',
  enabled: true,
  sortOrder: 0,
  pricePolicy: 'per_token',
  billingMode: 'usage',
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
      act(() => h.api.triggerAction(EXPORT_ACTION))
      expect(h.api.dialog?.intent).toBe('exportPaymentReconciliation')
    } finally {
      h.dispose()
    }
  })

  test('触发导出动作打开日期对话框，默认昨天（T+1）', () => {
    const h = mount({}, { now: FIXED_NOW })
    try {
      act(() => h.api.triggerAction(EXPORT_ACTION))
      expect(h.api.dialog).toEqual({
        intent: 'exportPaymentReconciliation',
        day: '2026-12-17',
        dayError: null,
        recipient: '',
        recipientError: null,
        submitting: false,
      })
    } finally {
      h.dispose()
    }
  })

  test('空 / 非法日期在本地校验拦截，不调用端口', async () => {
    const calls: string[] = []
    const h = mount(
      {
        exportPaymentReconciliationCsv: async (day) => {
          calls.push(day)
          return new Blob()
        },
      },
      { now: FIXED_NOW },
    )
    try {
      act(() => h.api.triggerAction(EXPORT_ACTION))
      act(() => h.api.setDialogDay(''))
      act(() => h.api.confirmDialog())
      expect(h.api.dialog?.dayError).toBe('empty')
      expect(calls).toEqual([])

      act(() => h.api.setDialogDay('2026-02-30'))
      act(() => h.api.confirmDialog())
      expect(h.api.dialog?.dayError).toBe('invalid')
      expect(calls).toEqual([])
      expect(h.device.downloads).toEqual([])
    } finally {
      h.dispose()
    }
  })

  test('确认调用端口并触发下载，对象 URL 用后即 revoke', async () => {
    const calls: Array<{ day: string; aborted: boolean; hasSignal: boolean }> = []
    const blob = new Blob(['day,order\n'], { type: 'text/csv' })
    const h = mount(
      {
        exportPaymentReconciliationCsv: async (day, signal) => {
          calls.push({ day, aborted: signal?.aborted ?? false, hasSignal: signal !== undefined })
          return blob
        },
      },
      { now: FIXED_NOW },
    )
    try {
      act(() => h.api.triggerAction(EXPORT_ACTION))
      act(() => h.api.setDialogDay('2026-12-16'))
      await runAction(() => h.api.confirmDialog())
      expect(calls).toEqual([{ day: '2026-12-16', aborted: false, hasSignal: true }])
      expect(h.api.dialog).toBeNull()
      expect(h.device.downloads).toEqual([
        { url: 'blob:fake-device/1', filename: 'reconciliation-2026-12-16.csv' },
      ])
      expect(h.device.activeObjectUrls.size).toBe(0)
      expect(h.device.revokedObjectUrls).toEqual(['blob:fake-device/1'])
      expect(h.api.notice).toEqual({
        tone: 'info',
        messageKey: 'admin.exportReconciliation.notice.done',
      })
    } finally {
      h.dispose()
    }
  })

  test('端口未返回真实 Blob（null）：Notice 提示不可用，不触发下载', async () => {
    const h = mount(
      { exportPaymentReconciliationCsv: async () => null as unknown as Blob },
      { now: FIXED_NOW },
    )
    try {
      act(() => h.api.triggerAction(EXPORT_ACTION))
      await runAction(() => h.api.confirmDialog())
      expect(h.api.dialog).toBeNull()
      expect(h.device.downloads).toEqual([])
      expect(h.device.activeObjectUrls.size).toBe(0)
      expect(h.api.notice).toEqual({
        tone: 'warning',
        messageKey: 'admin.exportReconciliation.notice.unavailable',
      })
    } finally {
      h.dispose()
    }
  })

  test('端口抛 unavailable：Notice 提示不可用，不触发下载', async () => {
    const h = mount(
      {
        exportPaymentReconciliationCsv: async () => {
          throw { kind: 'unavailable', status: 503, code: 'payment.unavailable', message: '' }
        },
      },
      { now: FIXED_NOW },
    )
    try {
      act(() => h.api.triggerAction(EXPORT_ACTION))
      await runAction(() => h.api.confirmDialog())
      expect(h.api.dialog).toBeNull()
      expect(h.device.downloads).toEqual([])
      expect(h.api.notice).toEqual({
        tone: 'warning',
        messageKey: 'admin.exportReconciliation.notice.unavailable',
      })
    } finally {
      h.dispose()
    }
  })

  test('端口抛 forbidden / 网络错误：Notice 保留真实分类明细，不触发下载', async () => {
    const cases = [
      {
        failure: { kind: 'forbidden', status: 403, code: 'payment.forbidden', message: 'denied' },
        detail: 'forbidden: denied',
      },
      {
        failure: { kind: 'network', status: 0, code: '', message: 'network down' },
        detail: 'network: network down',
      },
    ]
    for (const entry of cases) {
      const h = mount(
        {
          exportPaymentReconciliationCsv: async () => {
            throw entry.failure
          },
        },
        { now: FIXED_NOW },
      )
      try {
        act(() => h.api.triggerAction(EXPORT_ACTION))
        await runAction(() => h.api.confirmDialog())
        expect(h.api.dialog).toBeNull()
        expect(h.device.downloads).toEqual([])
        expect(h.api.notice).toEqual({
          tone: 'danger',
          messageKey: 'admin.exportReconciliation.notice.failed',
          detail: entry.detail,
        })
      } finally {
        h.dispose()
      }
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
        messageKey: 'admin.exportReconciliation.notice.failed',
        detail: 'forbidden: denied',
      })
    } finally {
      h.dispose()
    }
  })

  test('重复确认会 abort 上一次在途请求，只保留最后一次结果', async () => {
    const first = deferred<Blob>()
    const second = deferred<Blob>()
    const signals: AbortSignal[] = []
    let call = 0
    const h = mount(
      {
        exportPaymentReconciliationCsv: async (_day, signal) => {
          if (signal) signals.push(signal)
          call += 1
          return call === 1 ? first.promise : second.promise
        },
      },
      { now: FIXED_NOW },
    )
    try {
      act(() => h.api.triggerAction(EXPORT_ACTION))
      act(() => h.api.confirmDialog())
      expect(h.api.dialog?.submitting).toBe(true)
      act(() => h.api.confirmDialog())
      expect(signals).toHaveLength(2)
      expect(signals[0]?.aborted).toBe(true)
      expect(signals[1]?.aborted).toBe(false)

      await act(async () => {
        first.resolve(new Blob(['stale']))
        await first.promise
      })
      expect(h.device.downloads).toEqual([])
      expect(h.api.dialog?.submitting).toBe(true)

      await act(async () => {
        second.resolve(new Blob(['fresh']))
        await second.promise
      })
      expect(h.api.dialog).toBeNull()
      expect(h.device.downloads).toHaveLength(1)
      expect(h.device.downloads[0]?.filename).toBe('reconciliation-2026-12-17.csv')
    } finally {
      h.dispose()
    }
  })

  test('取消与卸载都会 abort 在途请求且不落下载', async () => {
    const pending = deferred<Blob>()
    const signals: AbortSignal[] = []
    const h = mount(
      {
        exportPaymentReconciliationCsv: async (_day, signal) => {
          if (signal) signals.push(signal)
          return pending.promise
        },
      },
      { now: FIXED_NOW },
    )

    act(() => h.api.triggerAction(EXPORT_ACTION))
    act(() => h.api.confirmDialog())
    act(() => h.api.cancelDialog())
    expect(h.api.dialog).toBeNull()
    expect(signals[0]?.aborted).toBe(true)

    await act(async () => {
      pending.resolve(new Blob(['late']))
      await pending.promise
    })
    expect(h.device.downloads).toEqual([])
    h.dispose()
  })

  test('卸载时 abort 在途请求，不触发下载', async () => {
    const pending = deferred<Blob>()
    const signals: AbortSignal[] = []
    const h = mount(
      {
        exportPaymentReconciliationCsv: async (_day, signal) => {
          if (signal) signals.push(signal)
          return pending.promise
        },
      },
      { now: FIXED_NOW },
    )

    act(() => h.api.triggerAction(EXPORT_ACTION))
    act(() => h.api.confirmDialog())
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
            report: { day, runId: 'run-1', checked: 0, mismatched: 0, items: [] },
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
        runPaymentReconciliation: async (day, signal) => {
          calls.push({ day, hasSignal: signal !== undefined })
          return {
            ok: true,
            report: {
              day,
              runId: 'run-9',
              checked: 7,
              mismatched: 2,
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

  test('逻辑模型新建：intent 打开编辑器，提交走 create 端口并在成功后关闭刷新', async () => {
    const calls: LogicalModelDraft[] = []
    let reloads = 0
    const h = mount(
      {
        createLogicalModel: async (input) => {
          calls.push(input)
          return { ok: true, key: 'lm-1', revision: null }
        },
      },
      { onReload: () => (reloads += 1) },
    )
    try {
      act(() => h.api.triggerAction(CREATE_LOGICAL_MODEL_ACTION))
      expect(h.api.logicalModelDialog).toEqual({
        intent: 'createLogicalModel',
        row: null,
        submitting: false,
      })
      await runAction(() => h.api.submitLogicalModel(MODEL_DRAFT))
      expect(calls).toEqual([MODEL_DRAFT])
      expect(h.api.logicalModelDialog).toBeNull()
      expect(h.api.notice).toEqual({
        tone: 'info',
        messageKey: 'admin.logicalModel.notice.created',
      })
      expect(reloads).toBe(1)
    } finally {
      h.dispose()
    }
  })

  test('发布修订：行内动作打开发布弹窗并按行 id 提交 JSON', async () => {
    const calls: Array<{ modelId: string; input: { capabilitySpecJson: string; defaultOptionsJson: string } }> = []
    let reloads = 0
    const h = mount(
      {
        publishLogicalRevision: async (modelId, input) => {
          calls.push({ modelId, input })
          return { ok: true, key: 'rev-1', revision: 2 }
        },
      },
      { onReload: () => (reloads += 1) },
    )
    try {
      act(() => h.api.triggerAction(PUBLISH_LOGICAL_REVISION_ACTION, MODEL_ROW))
      expect(h.api.publishDialog).toEqual({
        modelId: 'lm-1',
        code: 'gpt-x',
        submitting: false,
      })
      const input = { capabilitySpecJson: '{"chat":true}', defaultOptionsJson: '{"temp":0.7}' }
      await runAction(() => h.api.submitLogicalRevision(input))
      expect(calls).toEqual([{ modelId: 'lm-1', input }])
      expect(h.api.publishDialog).toBeNull()
      expect(h.api.notice).toEqual({
        tone: 'info',
        messageKey: 'admin.logicalModel.notice.published',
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

  test('路由动作拉取详情并冻结 revisionId：保存时覆盖过期入参并刷新 detail', async () => {
    const calls: LogicalRouteDraft[] = []
    let detailReads = 0
    const refreshed: LogicalModelDetailView = {
      ...MODEL_DETAIL,
      routes: [
        { id: 'r1', revisionId: 'rev-1', channelModelId: 'cm-1', enabled: true, priority: 1, weight: 1 },
      ],
    }
    const h = mount({
      getLogicalModelDetail: async () => {
        detailReads += 1
        return detailReads === 1 ? MODEL_DETAIL : refreshed
      },
      saveLogicalRoute: async (input) => {
        calls.push(input)
        return { ok: true, key: 'r1', revision: null }
      },
    })
    try {
      await runAction(() =>
        h.api.triggerRowAction(MANAGE_LOGICAL_ROUTES_ACTION, MODEL_ROW, [MODEL_ROW], 'model'),
      )
      expect(h.api.logicDetailDialog).toMatchObject({
        mode: 'routes',
        modelId: 'lm-1',
        code: 'gpt-x',
        revisionId: 'rev-1',
        loading: false,
        submitting: false,
      })
      expect(h.api.logicDetailDialog?.detail).toEqual(MODEL_DETAIL)

      await runAction(() =>
        h.api.saveLogicRoute({
          id: 'r1',
          logicalModelRevisionId: 'stale-revision',
          channelModelId: 'cm-1',
          enabled: true,
          priority: 1,
          weight: 1,
        }),
      )
      expect(calls).toEqual([
        {
          id: 'r1',
          logicalModelRevisionId: 'rev-1',
          channelModelId: 'cm-1',
          enabled: true,
          priority: 1,
          weight: 1,
        },
      ])
      expect(h.api.logicDetailDialog?.detail).toEqual(refreshed)
      expect(h.api.notice).toEqual({ tone: 'info', messageKey: 'admin.logicalModel.notice.saved' })
      expect(detailReads).toBe(2)

      act(() => h.api.cancelLogicDialog())
      expect(h.api.logicDetailDialog).toBeNull()
    } finally {
      h.dispose()
    }
  })

  test('模型未发布修订时禁止写路由 / SKU：落 noRevision 且不发请求', async () => {
    let writes = 0
    const h = mount({
      getLogicalModelDetail: async () => ({ ...MODEL_DETAIL, revision: undefined }),
      saveLogicalRoute: async () => {
        writes += 1
        return { ok: true, key: 'r1', revision: null }
      },
      saveLogicalPriceSKU: async () => {
        writes += 1
        return { ok: true, key: 'sku-1', revision: null }
      },
    })
    try {
      await runAction(() =>
        h.api.triggerRowAction(MANAGE_LOGICAL_ROUTES_ACTION, MODEL_ROW, [MODEL_ROW], 'model'),
      )
      expect(h.api.logicDetailDialog?.revisionId).toBeNull()
      await runAction(() =>
        h.api.saveLogicRoute({
          logicalModelRevisionId: 'rev-9',
          channelModelId: 'cm-1',
          enabled: true,
          priority: 0,
          weight: 1,
        }),
      )
      expect(writes).toBe(0)
      expect(h.api.notice).toEqual({
        tone: 'warning',
        messageKey: 'admin.logicalModel.notice.noRevision',
      })
      expect(h.api.logicDetailDialog).not.toBeNull()
    } finally {
      h.dispose()
    }
  })
})

describe('use-admin-action：协议目录按需加载与能力规格查表', () => {
  const CREATE_CHANNEL_MODEL: ConfigAction = {
    key: 'createChannelModel',
    labelKey: 'admin.action.createChannelModel',
    intent: 'createChannelModel',
  }
  const PUBLISH_ACTION: ConfigAction = {
    key: 'publishLogicalRevision',
    labelKey: 'admin.action.publishLogicalRevision',
    intent: 'publishLogicalRevision',
  }
  const PROTOCOL_ROW: ProtocolMetadataDTO = {
    id: 'acme.video.v1',
    version: '1',
    name: 'Acme Video',
    vendor: 'acme',
    categories: ['video'],
    scopes: ['admin.system-channel'],
    enabled: true,
    capabilities: { quality: { control: 'select', kind: 'quality', values: ['high'] } },
  }

  test('打开渠道模型弹窗读一次目录并缓存；按协议 id 查能力规格', async () => {
    let calls = 0
    const h = mount({
      listProtocols: async () => {
        calls += 1
        return [PROTOCOL_ROW]
      },
    })
    try {
      await runAction(() => h.api.triggerAction(CREATE_CHANNEL_MODEL))
      expect(calls).toBe(1)
      expect(h.api.protocols).toEqual([PROTOCOL_ROW])

      await runAction(() => h.api.triggerAction(CREATE_CHANNEL_MODEL))
      expect(calls).toBe(1)

      expect(capabilityOfFn(h.api.protocols, 'acme.video.v1')).toEqual(PROTOCOL_ROW.capabilities)
      expect(capabilityOfFn(h.api.protocols, 'missing')).toBeUndefined()
      expect(capabilityOfFn(h.api.protocols, undefined)).toBeUndefined()

      // 行携带协议 id（装配层按 source_channel_model_id 解析）时发布弹窗拿到能力规格；
      // 缺省行降级为 undefined（Textarea）。
      await runAction(() => h.api.triggerAction(PUBLISH_ACTION, { ...MODEL_ROW, protocolId: PROTOCOL_ROW.id }))
      expect(h.api.publishDialog?.protocolId).toBe(PROTOCOL_ROW.id)
      expect(h.api.publishCapabilitySpec).toEqual(PROTOCOL_ROW.capabilities)
      await runAction(() => h.api.triggerAction(PUBLISH_ACTION, MODEL_ROW))
      expect(h.api.publishCapabilitySpec).toBeUndefined()
    } finally {
      h.dispose()
    }
  })
})
