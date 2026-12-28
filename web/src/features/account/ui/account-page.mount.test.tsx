import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * account 页面外壳挂载回归：未接入回退端口下，设置页导航 + profile 面板
 * 能完整渲染；不接真实后端、不造假数据。（推广页归 features/affiliate。）
 */

const win = new Window({ url: 'http://localhost:5274/settings' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

describe('account 页面外壳（未接入回退）', () => {
  test('SettingsPage 渲染左侧导航与 profile 分组', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { SettingsPage } = await import('./settings-page')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')

    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../messages/zh-CN')).default
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    await act(async () => {
      root.render(
        createElement(
          DeviceProvider,
          { ports: createFakeDevicePorts() },
          createElement(MemoryRouter, null, createElement(SettingsPage)),
        ),
      )
    })

    const nav = win.document.querySelector('nav[aria-label]')
    expect(nav).not.toBeNull()
    expect(win.document.body.textContent).toContain(zh['account.section.profile'])
    root.unmount()
  })

  test('未接入回退下存储分组渲染用量缺口提示与账本空态', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { SettingsPage } = await import('./settings-page')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')

    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../messages/zh-CN')).default
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    await act(async () => {
      root.render(
        createElement(
          DeviceProvider,
          { ports: createFakeDevicePorts() },
          createElement(
            MemoryRouter,
            { initialEntries: ['/account?section=storage'] },
            createElement(SettingsPage),
          ),
        ),
      )
    })

    expect(win.document.body.textContent).toContain(zh['account.storage.quotaTitle'])
    expect(win.document.body.textContent).toContain(zh['account.storage.quotaUnavailable'])
    expect(win.document.body.textContent).toContain(zh['account.storage.grantsEmpty'])
    root.unmount()
  })
})
