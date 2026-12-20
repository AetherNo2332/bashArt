import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { FakeDevicePorts } from '@/foundation/device'
import type { AdminPorts } from '../model/ports'
import type { AdminConfigData } from '../hooks/use-admin-data'
import type { AdminConfig } from '../model/types'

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

const READY_DATA: AdminConfigData = { status: 'ready', rows: [], record: null, overview: null, page: 1 }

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

  test('payments：有 intent 的动作打开日期对话框，校验非法日期并提示', async () => {
    const zh = await loadMessages()
    const calls: string[] = []
    const view = await mount(configById('payments')!, {
      exportPaymentReconciliationCsv: async (day) => {
        calls.push(day)
        return new Blob(['day,order\n'])
      },
    })
    try {
      const trigger = view.buttonByText(zh['admin.action.exportReconciliation'])
      expect(trigger).toBeDefined()
      expect(trigger?.disabled).toBe(false)
      await view.click(trigger)

      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      const input = dialog!.querySelector('input') as HTMLInputElement
      expect(input.value).toBe('2026-12-17')

      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement

      await view.setInputValue(input, '')
      await view.click(confirm)
      expect(dialog!.textContent).toContain(zh['admin.exportReconciliation.error.empty'])
      expect(calls).toEqual([])

      await view.setInputValue(input, '2026-13-40')
      await view.click(confirm)
      expect(dialog!.textContent).toContain(zh['admin.exportReconciliation.error.invalid'])
      expect(calls).toEqual([])
    } finally {
      await view.cleanup()
    }
  })

  test('payments：确认合法日期调用端口、经设备端口下载并展示成功 Notice', async () => {
    const zh = await loadMessages()
    const calls: Array<{ day: string; hasSignal: boolean }> = []
    const view = await mount(configById('payments')!, {
      exportPaymentReconciliationCsv: async (day, signal) => {
        calls.push({ day, hasSignal: signal !== undefined })
        return new Blob(['day,order\n2026-12-16,o1\n'], { type: 'text/csv' })
      },
    })
    try {
      await view.click(view.buttonByText(zh['admin.action.exportReconciliation']))
      const dialog = view.dialog()!
      const input = dialog.querySelector('input') as HTMLInputElement
      await view.setInputValue(input, '2026-12-16')
      const confirm = Array.from(dialog.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)

      expect(calls).toEqual([{ day: '2026-12-16', hasSignal: true }])
      expect(view.dialog()).toBeNull()
      expect(view.device.downloads).toEqual([
        { url: 'blob:fake-device/1', filename: 'reconciliation-2026-12-16.csv' },
      ])
      expect(view.device.activeObjectUrls.size).toBe(0)
      expect(win.document.body.textContent).toContain(zh['admin.exportReconciliation.notice.done'])
    } finally {
      await view.cleanup()
    }
  })

  test('payments：端口返回 null 时展示 Notice 且不落假文件', async () => {
    const zh = await loadMessages()
    const view = await mount(configById('payments')!, {
      exportPaymentReconciliationCsv: async () => null,
    })
    try {
      await view.click(view.buttonByText(zh['admin.action.exportReconciliation']))
      const dialog = view.dialog()!
      const confirm = Array.from(dialog.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)

      expect(view.dialog()).toBeNull()
      expect(view.device.downloads).toEqual([])
      expect(win.document.body.textContent).toContain(
        zh['admin.exportReconciliation.notice.unavailable'],
      )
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
      // 顶部导出批次 CSV + 行内明细入口两个按钮。
      expect(win.document.querySelectorAll('button')).toHaveLength(2)
    } finally {
      await view.cleanup()
    }
  })
})
