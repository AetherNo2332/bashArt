import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AdminPorts } from '../../model/ports'
import type { AdminRow, AdminTaskPolicy } from '../../model/types'
import type { SettingsCenter } from './settings-center'

/**
 * 设置中心挂载回归：默认落外观面板、表单项切换、专有策略面板切换与跨分组状态隔离。
 */

const win = new Window({ url: 'http://localhost:5274/admin/settings' })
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
scope.EventTarget = win.EventTarget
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
let Center: typeof SettingsCenter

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
  ;({ SettingsCenter: Center } = await import('./settings-center'))
  await initI18n()
  await changeLocale('zh-CN')
})

const APPEARANCE_ROW: AdminRow = {
  revision: 3,
  brandName: 'Brand Alpha',
  updates: { enabled: true, current_version: 'v1.0.0', releases: [] },
}

const FEATURES_ROW: AdminRow = {
  revision: 2,
  welcomeEnabled: true,
  shortDramaEnabled: false,
}

const TASK_POLICY: AdminTaskPolicy = {
  workerConcurrency: 8,
  activeTaskLimit: 5,
  imageTimeoutMinutes: 8,
  textTimeoutMinutes: 8,
  audioTimeoutMinutes: 8,
  videoTimeoutMinutes: 60,
  defaultTimeoutMinutes: 10,
}

function portsWith(scopes: string[]): AdminPorts {
  return {
    ...createUnavailableAdminPorts(),
    getPolicySetting: async (policyKey) => {
      scopes.push(policyKey)
      if (policyKey === 'site_appearance') return APPEARANCE_ROW
      if (policyKey === 'feature_availability') return FEATURES_ROW
      return null
    },
    getTaskPolicy: async () => ({ policy: TASK_POLICY, revision: 4 }),
  }
}

async function mount(ports: AdminPorts) {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        DeviceProvider,
        { ports: createFakeDevicePorts() },
        createElement(TooltipProvider, null, createElement(Center, { ports })),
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
    await Promise.resolve()
  })
}

async function clickEl(target: unknown) {
  const element = target as { dispatchEvent(event: Event): boolean } | null | undefined
  if (!element) throw new Error('click target not found')
  await act(async () => {
    element.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
  })
  await flush()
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

function buttonByAttr(root: ButtonQueryRoot, attr: string, value: string): HTMLButtonElement {
  const found = (root as unknown as ParentNode).querySelector(`button[${attr}="${value}"]`)
  if (!found) throw new Error(`button[${attr}="${value}"] not found`)
  return found as unknown as HTMLButtonElement
}

function inputValues(root: ButtonQueryRoot): string[] {
  return Array.from(root.querySelectorAll('input')).map((input) =>
    (input as unknown as HTMLInputElement).value,
  )
}

describe('SettingsCenter：F 组设置中心主子布局', () => {
  test('默认选中首项 appearance，渲染专有外观面板', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const scopes: string[] = []
    const mounted = await mount(portsWith(scopes))
    try {
      expect(buttonByAttr(mounted.host, 'data-settings-item', 'appearance').getAttribute('aria-pressed')).toBe('true')
      expect(mounted.host.textContent).toContain(zh['admin.config.appearance.title'])
      expect(mounted.host.textContent).toContain(zh['admin.config.appearance.description'])
      expect(mounted.host.textContent).toContain(zh['admin.appearance.updatesEnabled'])
      expect(mounted.host.textContent).toContain(zh['admin.field.brandName'])
      expect(inputValues(mounted.host)).toContain('Brand Alpha')
      expect(scopes).toContain('site_appearance')
      expect(scopes).not.toContain('feature_availability')
    } finally {
      mounted.unmount()
    }
  })

  test('点击 form 项 features，渲染对应开关且不残留外观字段', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const scopes: string[] = []
    const mounted = await mount(portsWith(scopes))
    try {
      await clickEl(buttonByText(mounted.host, zh['admin.config.features.title']))
      expect(buttonByAttr(mounted.host, 'data-settings-item', 'features').getAttribute('aria-pressed')).toBe('true')
      expect(mounted.host.textContent).toContain(zh['admin.field.welcomeEnabled'])
      expect(mounted.host.textContent).toContain(zh['admin.field.shortDramaEnabled'])
      expect(mounted.host.textContent).not.toContain(zh['admin.appearance.updatesEnabled'])
      expect(inputValues(mounted.host)).not.toContain('Brand Alpha')
      expect(scopes).toContain('feature_availability')
    } finally {
      mounted.unmount()
    }
  })

  test('点击专有面板项 task-policy，渲染策略表单而非通用 ConfigForm', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const scopes: string[] = []
    const mounted = await mount(portsWith(scopes))
    try {
      await clickEl(buttonByAttr(mounted.host, 'data-settings-item', 'task-policy'))
      expect(buttonByAttr(mounted.host, 'data-settings-item', 'task-policy').getAttribute('aria-pressed')).toBe('true')
      expect(mounted.host.textContent).toContain(zh['admin.config.task-policy.title'])
      expect(mounted.host.textContent).toContain(zh['admin.taskPolicy.revision'].replace('{revision}', '4'))
      expect(mounted.host.textContent).toContain(zh['admin.taskPolicy.field.workerConcurrency'])
      expect(mounted.host.textContent).toContain(zh['admin.taskPolicy.save'])
      expect(mounted.host.textContent).not.toContain(zh['admin.field.welcomeEnabled'])
      expect(inputValues(mounted.host)).not.toContain('Brand Alpha')
    } finally {
      mounted.unmount()
    }
  })

  test('分组切换不串数据：运行策略 → 系统与扩展 → 站点及外观', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const scopes: string[] = []
    const mounted = await mount(portsWith(scopes))
    try {
      await clickEl(buttonByAttr(mounted.host, 'data-settings-group', 'admin.taskPolicy.section.scalars'))
      expect(buttonByAttr(mounted.host, 'data-settings-item', 'task-policy').getAttribute('aria-pressed')).toBe('true')
      expect(mounted.host.textContent).toContain(zh['admin.taskPolicy.field.activeTaskLimit'])

      await clickEl(buttonByAttr(mounted.host, 'data-settings-group', 'admin.group.skills'))
      expect(buttonByAttr(mounted.host, 'data-settings-item', 'agent').getAttribute('aria-pressed')).toBe('true')
      expect(mounted.host.textContent).toContain(zh['admin.config.agent.title'])
      expect(mounted.host.textContent).toContain(zh['admin.field.slotCount'])
      expect(mounted.host.textContent).toContain(zh['admin.gap.B-05'])
      expect(mounted.host.textContent).not.toContain(zh['admin.taskPolicy.field.activeTaskLimit'])

      await clickEl(buttonByAttr(mounted.host, 'data-settings-group', 'admin.config.appearance.title'))
      expect(buttonByAttr(mounted.host, 'data-settings-item', 'appearance').getAttribute('aria-pressed')).toBe('true')
      expect(inputValues(mounted.host)).toContain('Brand Alpha')
      expect(mounted.host.textContent).not.toContain(zh['admin.field.slotCount'])
      expect(mounted.host.textContent).not.toContain(zh['admin.taskPolicy.field.activeTaskLimit'])
    } finally {
      mounted.unmount()
    }
  })
})
