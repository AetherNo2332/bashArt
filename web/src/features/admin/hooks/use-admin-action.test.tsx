import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { FakeDevicePorts } from '@/foundation/device'
import type { AdminPorts } from '../model/ports'
import type { ConfigAction } from '../model/types'
import type { useAdminAction } from './use-admin-action'

/**
 * `use-admin-action` 窄测：intent 策略分发、日期校验、端口调用 + 下载、
 * null / 异常回退、重复确认与卸载 abort。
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

const EXPORT_ACTION: ConfigAction = {
  key: 'exportReconciliation',
  labelKey: 'admin.action.exportReconciliation',
  variant: 'outline',
  intent: 'exportPaymentReconciliation',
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
  exportCsv: AdminPorts['exportPaymentReconciliationCsv'],
  options: { now?: () => number; device?: FakeDevicePorts } = {},
): Harness {
  const device = options.device ?? createFakeDevicePorts()
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    exportPaymentReconciliationCsv: exportCsv,
  }
  let api: ActionApi | null = null
  function Probe() {
    api = useAdminActionHook(ports, { now: options.now })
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

const FIXED_NOW = () => new Date(2026, 11, 18, 10, 0, 0).getTime()

describe('useAdminAction', () => {
  test('未声明 intent 的动作不打开任何对话框', () => {
    const h = mount(async () => null, { now: FIXED_NOW })
    try {
      act(() => h.api.triggerAction({ key: 'new', labelKey: 'admin.common.new' }))
      expect(h.api.dialog).toBeNull()
      act(() => h.api.triggerAction(EXPORT_ACTION))
      expect(h.api.dialog?.intent).toBe('exportPaymentReconciliation')
    } finally {
      h.dispose()
    }
  })

  test('触发导出动作打开日期对话框，默认昨天（T+1）', () => {
    const h = mount(async () => null, { now: FIXED_NOW })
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
    const h = mount(async (day) => {
      calls.push(day)
      return new Blob()
    }, { now: FIXED_NOW })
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
    const h = mount(async (day, signal) => {
      calls.push({ day, aborted: signal?.aborted ?? false, hasSignal: signal !== undefined })
      return blob
    }, { now: FIXED_NOW })
    try {
      act(() => h.api.triggerAction(EXPORT_ACTION))
      act(() => h.api.setDialogDay('2026-12-16'))
      await act(async () => {
        h.api.confirmDialog()
        await Promise.resolve()
      })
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

  test('端口返回 null：Notice 提示不可用，不触发下载', async () => {
    const h = mount(async () => null, { now: FIXED_NOW })
    try {
      act(() => h.api.triggerAction(EXPORT_ACTION))
      await act(async () => {
        h.api.confirmDialog()
        await Promise.resolve()
      })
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

  test('端口抛错：Notice 提示失败，不触发下载', async () => {
    const h = mount(async () => {
      throw { kind: 'forbidden', status: 403, message: 'denied' }
    }, { now: FIXED_NOW })
    try {
      act(() => h.api.triggerAction(EXPORT_ACTION))
      await act(async () => {
        h.api.confirmDialog()
        await Promise.resolve()
      })
      expect(h.api.dialog).toBeNull()
      expect(h.device.downloads).toEqual([])
      expect(h.api.notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.exportReconciliation.notice.failed',
      })
    } finally {
      h.dispose()
    }
  })

  test('重复确认会 abort 上一次在途请求，只保留最后一次结果', async () => {
    const first = deferred<Blob | null>()
    const second = deferred<Blob | null>()
    const signals: AbortSignal[] = []
    let call = 0
    const h = mount(async (_day, signal) => {
      if (signal) signals.push(signal)
      call += 1
      return call === 1 ? first.promise : second.promise
    }, { now: FIXED_NOW })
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
    const pending = deferred<Blob | null>()
    const signals: AbortSignal[] = []
    const h = mount(async (_day, signal) => {
      if (signal) signals.push(signal)
      return pending.promise
    }, { now: FIXED_NOW })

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
    const pending = deferred<Blob | null>()
    const signals: AbortSignal[] = []
    const h = mount(async (_day, signal) => {
      if (signal) signals.push(signal)
      return pending.promise
    }, { now: FIXED_NOW })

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
})