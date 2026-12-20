import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { FakeDevicePorts } from '@/foundation/device'
import type { AdminPorts } from '../model/ports'
import type { AdminRow } from '../model/types'

/**
 * 后台存储资源面板挂载回归：行选择 / 全选 / 半选 / 清空、批量删除二次确认、
 * deleted / failed / referenced 仲裁摘要如实展示、失败抛错保留选择、删除后重读列表与统计。
 * 不接真实后端；端口以注入 fake 实现覆盖。
 */

const win = new Window({ url: 'http://localhost:5274/admin/resources' })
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
let StorageResourcesPanel: typeof import('./storage-resources-panel')['StorageResourcesPanel']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ StorageResourcesPanel } = await import('./storage-resources-panel'))
})

const ROWS: AdminRow[] = [
  { id: 'res1', user: 'u1', kind: 'image', storageLocation: 'local', size: 1024, time: '2026-12-18T00:00:00Z' },
  { id: 'res2', user: 'u2', kind: 'video', storageLocation: 'object_storage', size: 2048, time: '2026-12-18T01:00:00Z' },
]

interface FakePorts {
  listCalls: number
  statsCalls: number
  deleteCalls: string[][]
  deleteSummary: { deleted: string[]; failed: string[]; referenced: string[] }
  deleteShouldReject: boolean
}

async function mount(overrides: Partial<AdminPorts> = {}, fake: Partial<FakePorts> = {}) {
  const device = createFakeDevicePorts()
  const state: FakePorts = {
    listCalls: 0,
    statsCalls: 0,
    deleteCalls: [],
    deleteSummary: { deleted: [], failed: [], referenced: [] },
    deleteShouldReject: false,
    ...fake,
  }
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    listStorageResources: async () => {
      state.listCalls += 1
      return { rows: ROWS, total: ROWS.length, page: 1 }
    },
    storageStats: async () => {
      state.statsCalls += 1
      return {
        totalResources: 2,
        totalStoredBytes: 3072,
        byKind: [],
        byLocation: [],
        pendingOffload: 0,
        failedDeletion: 0,
      }
    },
    deleteStorageResources: async (ids: string[]) => {
      state.deleteCalls.push(ids)
      if (state.deleteShouldReject) throw new Error('store unavailable')
      return state.deleteSummary
    },
    ...overrides,
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(StorageResourcesPanel, { ports })
  await _act(async () => {
    root.render(_createElement(DeviceProvider, { ports: device }, element))
  })

  const click = async (target: unknown) => {
    await _act(async () => {
      ;(target as HTMLElement).dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
  }
  const checkboxByAria = (aria: string) =>
    win.document.querySelector(`input[aria-label="${aria}"]`) as HTMLInputElement | null
  const deleteButton = () =>
    Array.from(win.document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('删除所选'),
    ) as HTMLButtonElement | undefined

  return {
    device,
    state,
    click,
    checkboxByAria,
    deleteButton,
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

describe('StorageResourcesPanel 批量删除闭环', () => {
  test('未选择时删除按钮禁用，且不渲染清空选择按钮', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const button = view.deleteButton()
      expect(button).toBeDefined()
      expect(button?.disabled).toBe(true)
      expect(win.document.body.textContent).not.toContain(zh['admin.resources.action.clearSelection'])
    } finally {
      await view.cleanup()
    }
  })

  test('勾选单行后计数更新，本页复选框半选；全选后清空选择按钮出现', async () => {
    const view = await mount()
    try {
      const rowCheckbox = view.checkboxByAria('选择资源 res1')
      expect(rowCheckbox).not.toBeNull()
      await view.click(rowCheckbox)

      let button = view.deleteButton()
      expect(button?.disabled).toBe(false)
      expect(button?.textContent).toContain('1')

      const pageCheckbox = view.checkboxByAria('选择本页')
      expect(pageCheckbox?.indeterminate).toBe(true)

      await view.click(pageCheckbox)
      expect(pageCheckbox?.indeterminate).toBe(false)
      expect(pageCheckbox?.checked).toBe(true)
      button = view.deleteButton()
      expect(button?.textContent).toContain('2')
      expect(win.document.body.textContent).toContain('清空选择')
    } finally {
      await view.cleanup()
    }
  })

  test('确认删除后调用真实端口、展示全量删除摘要、清空选择并重读列表与统计', async () => {
    const zh = await loadMessages()
    const view = await mount({}, {
      deleteSummary: { deleted: ['res1', 'res2'], failed: [], referenced: [] },
    })
    try {
      await view.click(view.checkboxByAria('选择资源 res1'))
      await view.click(view.checkboxByAria('选择资源 res2'))
      await view.click(view.deleteButton())

      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)

      expect(view.state.deleteCalls).toEqual([['res1', 'res2']])
      expect(win.document.body.textContent).toContain(
        zh['admin.resources.delete.done'].replace('{deleted}', '2').replace('{failed}', '0').replace('{referenced}', '0'),
      )
      // 删除后清空选择：按钮回到禁用态；列表与统计均被重读。
      expect(view.deleteButton()?.disabled).toBe(true)
      expect(view.state.listCalls).toBeGreaterThanOrEqual(2)
      expect(view.state.statsCalls).toBeGreaterThanOrEqual(2)
    } finally {
      await view.cleanup()
    }
  })

  test('部分失败与被引用资源如实展示为警告摘要，已删除项不再保留选择', async () => {
    const zh = await loadMessages()
    const view = await mount({}, {
      deleteSummary: { deleted: ['res1'], failed: ['res2'], referenced: [] },
    })
    try {
      await view.click(view.checkboxByAria('选择资源 res1'))
      await view.click(view.checkboxByAria('选择资源 res2'))
      await view.click(view.deleteButton())
      const dialog = view.dialog()
      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)

      expect(view.state.deleteCalls).toEqual([['res1', 'res2']])
      expect(win.document.body.textContent).toContain(
        zh['admin.resources.delete.done'].replace('{deleted}', '1').replace('{failed}', '1').replace('{referenced}', '0'),
      )
      expect(view.deleteButton()?.disabled).toBe(true)
    } finally {
      await view.cleanup()
    }
  })

  test('端口抛错时展示失败提示并保留选择，不伪造成功回执', async () => {
    const zh = await loadMessages()
    const view = await mount({}, { deleteShouldReject: true })
    try {
      await view.click(view.checkboxByAria('选择资源 res1'))
      await view.click(view.deleteButton())
      const dialog = view.dialog()
      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)

      expect(view.state.deleteCalls).toEqual([['res1']])
      expect(win.document.body.textContent).toContain(zh['admin.resources.delete.requestFailed'])
      // 失败保留选择：按钮仍可用，未重读列表 / 统计。
      expect(view.deleteButton()?.disabled).toBe(false)
      expect(view.state.listCalls).toBe(1)
      expect(view.state.statsCalls).toBe(1)
    } finally {
      await view.cleanup()
    }
  })
})
