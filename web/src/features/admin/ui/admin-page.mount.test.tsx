import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * admin 页面外壳挂载回归：未接入回退端口下，半透明顶栏与子路由配置对象
 * 都要能完整渲染；无固定左侧栏，不接真实后端、不造假数据。
 */

const win = new Window({ url: 'http://localhost:5274/admin' })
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
scope.DocumentFragment = win.DocumentFragment
scope.SVGElement = win.SVGElement
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

describe('admin 页面外壳（未接入回退）', () => {
  test('AdminPage 渲染半透明顶栏（品牌/搜索/分类/日志/账户/返回）且没有固定左侧栏', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { AdminPage } = await import('./admin-page')

    await initI18n()
    await changeLocale('zh-CN')
    const device = createFakeDevicePorts()
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    await act(async () => {
      root.render(
        createElement(
          DeviceProvider,
          { ports: device },
          createElement(MemoryRouter, null, createElement(AdminPage)),
        ),
      )
    })

    const topbar = win.document.querySelector('[data-admin-topbar]')
    expect(topbar).not.toBeNull()
    expect(topbar?.querySelector('input[aria-label]')).not.toBeNull()
    expect(topbar?.textContent).toContain('bashArt')
    expect(win.document.querySelector('aside')).toBeNull()
    expect(win.document.querySelector('nav[aria-label]')).toBeNull()
    const zh = (await import('../messages/zh-CN')).default
    expect(win.document.body.textContent).toContain(zh['admin.config.overview.title'])
    expect(topbar?.textContent).toContain(zh['admin.shell.area'])
    expect(topbar?.textContent).toContain(zh['admin.shell.changelog'])
    expect(topbar?.textContent).toContain(zh['admin.shell.backToWorkspace'])
    root.unmount()
  })

  test('子路由 /admin/users 解析到用户管理配置对象', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { AdminPage } = await import('./admin-page')

    await initI18n()
    await changeLocale('zh-CN')
    const device = createFakeDevicePorts()
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    await act(async () => {
      root.render(
        createElement(
          DeviceProvider,
          { ports: device },
          createElement(
            MemoryRouter,
            { initialEntries: ['/admin/users'] },
            createElement(AdminPage),
          ),
        ),
      )
    })

    const zh = (await import('../messages/zh-CN')).default
    expect(win.document.body.textContent).toContain(zh['admin.config.users.title'])
    expect(win.document.querySelector('[data-admin-topbar]')).not.toBeNull()
    expect(win.document.querySelector('aside')).toBeNull()
    // 用户目录写面工具栏：批量禁用按钮在未接通回退下也随面板渲染。
    expect(win.document.body.textContent).toContain(zh['admin.action.bulkDisable'])
    root.unmount()
  })

  test('已接通页面不显示失真缺口 Notice；真缺后端页面保留 gap 文案', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { AdminPage } = await import('./admin-page')
    const zh = (await import('../messages/zh-CN')).default

    await initI18n()
    await changeLocale('zh-CN')

    const wired = [
      '/admin/payments',
      '/admin/payment-reconciliations',
      '/admin/settings/access',
      '/admin/settings/appearance',
      '/admin/settings/email',
      '/admin/announcements',
    ]
    const gapTexts = [
      zh['admin.gap.capability'],
      zh['admin.gap.B-05'],
      zh['admin.gap.B-06'],
    ]
    for (const path of wired) {
      const device = createFakeDevicePorts()
      const host = win.document.createElement('div')
      win.document.body.appendChild(host)
      const root = createRoot(host as unknown as HTMLDivElement)
      await act(async () => {
        root.render(
          createElement(
            DeviceProvider,
            { ports: device },
            createElement(MemoryRouter, { initialEntries: [path] }, createElement(AdminPage)),
          ),
        )
      })
      const text = win.document.body.textContent ?? ''
      for (const gapText of gapTexts) expect(text).not.toContain(gapText)
      root.unmount()
      host.remove()
    }

    const missing: Array<[string, string]> = [
      ['/admin/skills', zh['admin.gap.B-05']],
      ['/admin/settings/runtime-policy', zh['admin.gap.capability']],
      ['/admin/settings/agent', zh['admin.gap.B-05']],
    ]
    for (const [path, gapText] of missing) {
      const device = createFakeDevicePorts()
      const host = win.document.createElement('div')
      win.document.body.appendChild(host)
      const root = createRoot(host as unknown as HTMLDivElement)
      await act(async () => {
        root.render(
          createElement(
            DeviceProvider,
            { ports: device },
            createElement(MemoryRouter, { initialEntries: [path] }, createElement(AdminPage)),
          ),
        )
      })
      expect(win.document.body.textContent).toContain(gapText)
      root.unmount()
      host.remove()
    }
  })
})
