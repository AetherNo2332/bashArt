import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminConfigData } from '../hooks/use-admin-data'
import { configById } from '../model/route'
import type { AdminPorts, AdminWriteResult } from '../model/ports'
import type { AdminRow } from '../model/types'

/**
 * 站点外观面板挂载回归：
 * - 读轴记录里的 updates 公告（发布 / 块）投影到编辑器；
 * - 新增发布产生草稿并置 dirty；非法草稿前端拦截，不调用保存端口；
 * - 合法改动保存时合并品牌标量与 updates 子结构，携带 revision 做 CAS。
 * 不接真实后端；端口以注入 fake 覆盖。
 */

const win = new Window({ url: 'http://localhost:5274/admin/appearance' })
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
let AppearancePane: typeof import('./appearance-pane')['AppearancePane']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ AppearancePane } = await import('./appearance-pane'))
})

const FIXTURE: AdminRow = {
  revision: 3,
  brandName: 'Demo',
  updates: {
    enabled: true,
    current_version: 'v1.0.0',
    releases: [
      {
        id: 'r1',
        version: 'v1.0.0',
        title: '首次发布',
        date: '2026-12-20',
        blocks: [
          { id: 'b1', type: 'text', text: '更新内容', media_url: '', caption: '', layout: 'full' },
        ],
      },
    ],
  },
}

interface SaveCall {
  scope: string
  draft: AdminRow
  revision?: number | Record<string, number>
}

interface FakeState {
  saveCalls: SaveCall[]
  saveResult: AdminWriteResult
}

async function mount(fake: Partial<FakeState> = {}) {
  const device = createFakeDevicePorts()
  const state: FakeState = {
    saveCalls: [],
    saveResult: { ok: true, key: 'site_appearance', revision: 4 },
    ...fake,
  }
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    getPolicySetting: async () => FIXTURE,
    savePolicySetting: async (scope, draft, revision) => {
      state.saveCalls.push({ scope, draft, revision })
      return state.saveResult
    },
  }
  const config = configById('appearance')!
  const data: AdminConfigData = {
    status: 'ready',
    rows: [],
    record: FIXTURE,
    overview: null,
    page: 1,
    total: 0,
    pageSize: 20,
    filters: {},
    reload: () => undefined,
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const pane: ReactElement = _createElement(AppearancePane, { config, data, ports })
  await _act(async () => {
    root.render(_createElement(DeviceProvider, { ports: device }, pane))
  })
  const flush = async () => {
    await _act(async () => {
      for (let i = 0; i < 8; i += 1) await Promise.resolve()
    })
  }
  await flush()

  const click = async (target: unknown) => {
    await _act(async () => {
      ;(target as HTMLElement).dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await flush()
  }
  const buttons = () => Array.from(win.document.querySelectorAll('button')) as unknown as HTMLButtonElement[]
  const findByLabel = (label: string) =>
    buttons().find((button) => button.textContent?.trim() === label)

  return {
    state,
    click,
    buttons,
    findByLabel,
    text: () => win.document.body.textContent ?? '',
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('AppearancePane 交互', () => {
  test('挂载渲染记录中的 updates 发布与块', async () => {
    const view = await mount()
    try {
      const versionInput = win.document.querySelector('[aria-label="版本号"]') as HTMLInputElement | null
      const titleInput = win.document.querySelector('[aria-label="标题"]') as HTMLInputElement | null
      const bodyTextarea = win.document.querySelector('[aria-label="正文"]') as HTMLTextAreaElement | null
      expect(versionInput?.value).toBe('v1.0.0')
      expect(titleInput?.value).toBe('首次发布')
      expect(bodyTextarea?.value).toBe('更新内容')
    } finally {
      await view.cleanup()
    }
  })

  test('新增发布置 dirty；空发布草稿非法时保存不调用端口', async () => {
    const view = await mount()
    try {
      const addRelease = view.findByLabel('新增发布')
      expect(addRelease).not.toBeUndefined()
      await view.click(addRelease!)

      expect(view.text()).toContain('发布 2')
      const save = view.findByLabel('保存')
      expect(save?.disabled).toBe(true)
      await view.click(save!)
      expect(view.state.saveCalls).toHaveLength(0)
    } finally {
      await view.cleanup()
    }
  })

  test('合法改动保存合并品牌标量与 updates，携带 revision CAS', async () => {
    const view = await mount()
    try {
      // 关闭展示开关：合法草稿（关闭态允许空发布），产生 dirty。
      const enabledSwitch = win.document.querySelector(
        '[aria-label="展示版本更新公告"]',
      ) as HTMLButtonElement | null
      expect(enabledSwitch).not.toBeNull()
      await _act(async () => {
        enabledSwitch!.click()
      })
      const flush = async () => {
        await _act(async () => {
          for (let i = 0; i < 8; i += 1) await Promise.resolve()
        })
      }
      await flush()

      const save = view.findByLabel('保存')
      expect(save?.disabled).toBe(false)
      await view.click(save!)
      expect(view.state.saveCalls).toHaveLength(1)
      const call = view.state.saveCalls[0]!
      expect(call.revision).toBe(3)
      const wire = call.draft['updates'] as { enabled: boolean; releases: unknown[] }
      expect(wire.enabled).toBe(false)
      expect(wire.releases).toHaveLength(1)
      expect(call.draft['brandName']).toBe('Demo')
    } finally {
      await view.cleanup()
    }
  })
})
