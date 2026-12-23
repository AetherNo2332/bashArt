import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * admin 页面外壳挂载回归：未接入回退端口下，左侧分组导航（搜索 + 配置对象目录 +
 * 账户 / 日志 / 返回工作台）与子路由配置对象都要能完整渲染；不接真实后端、不造假数据。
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
  test('AdminPage 渲染左侧分组导航（品牌/搜索/日志/返回）与主区，不再挂旧顶栏', async () => {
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

    const sidebar = win.document.querySelector('[data-admin-sidebar]')
    expect(sidebar).not.toBeNull()
    expect(sidebar?.tagName).toBe('ASIDE')
    expect(sidebar?.querySelector('input[aria-label]')).not.toBeNull()
    expect(sidebar?.textContent).toContain('bashArt')
    expect(sidebar?.querySelector('nav[aria-label]')).not.toBeNull()
    expect(sidebar?.textContent).toContain('bashArt')
    expect(win.document.querySelector('[data-admin-topbar]')).toBeNull()
    expect(win.document.querySelector('[data-admin-main]')).not.toBeNull()
    const zh = (await import('../messages/zh-CN')).default
    expect(win.document.body.textContent).toContain(zh['admin.config.overview.title'])
    expect(sidebar?.textContent).toContain(zh['admin.shell.area'])
    expect(sidebar?.textContent).toContain(zh['admin.shell.changelog'])
    expect(sidebar?.textContent).toContain(zh['admin.shell.backToWorkspace'])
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
    expect(win.document.querySelector('[data-admin-sidebar]')).not.toBeNull()
    expect(win.document.querySelector('[data-admin-topbar]')).toBeNull()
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
      '/admin/settings/runtime-policy',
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

  test('channels 页挂真实健康摘要（只读一次）；workbench-tools 页渲染管理员目录行且不留 B-05 缺口', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { createUnavailableAdminPorts } = await import('../api/unavailable-ports')
    const { AdminPage } = await import('./admin-page')
    const zh = (await import('../messages/zh-CN')).default

    await initI18n()
    await changeLocale('zh-CN')

    let healthCalls = 0
    const channelsPorts = {
      ...createUnavailableAdminPorts(),
      listChannels: async () => ({ rows: [], total: 0, page: 1 }),
      listChannelHealth: async () => {
        healthCalls += 1
        return [
          {
            channelId: 'c1',
            channelName: 'Primary',
            enabled: true,
            calls24h: 5,
            success24h: 4,
            failure24h: 1,
            calls7d: 20,
            success7d: 18,
            failure7d: 2,
            lastFailureAt: '2026-12-20T10:00:00Z',
            recentFailures: [],
          },
        ]
      },
    }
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
            { initialEntries: ['/admin/channels'] },
            createElement(AdminPage, { ports: channelsPorts }),
          ),
        ),
      )
    })
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    const channelsText = win.document.body.textContent ?? ''
    expect(channelsText).toContain(zh['admin.config.channels.title'])
    expect(channelsText).toContain(zh['admin.channelHealth.title'])
    expect(channelsText).toContain('Primary')
    expect(channelsText).toContain('2026-12-20T10:00:00Z')
    expect(healthCalls).toBe(1)
    root.unmount()
    host.remove()

    const workbenchPorts = {
      ...createUnavailableAdminPorts(),
      listWorkbenchTools: async () => ({
        rows: [
          { id: 't1', name: 'White BG', kind: 'image', status: 'enabled', time: '2026-12-20T00:00:00Z' },
        ],
        total: 1,
        page: 1,
      }),
    }
    const host2 = win.document.createElement('div')
    win.document.body.appendChild(host2)
    const root2 = createRoot(host2 as unknown as HTMLDivElement)
    await act(async () => {
      root2.render(
        createElement(
          DeviceProvider,
          { ports: createFakeDevicePorts() },
          createElement(
            MemoryRouter,
            { initialEntries: ['/admin/workbench-tools'] },
            createElement(AdminPage, { ports: workbenchPorts }),
          ),
        ),
      )
    })
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    const workbenchText = win.document.body.textContent ?? ''
    expect(workbenchText).toContain(zh['admin.config.workbench-tools.title'])
    expect(workbenchText).toContain('White BG')
    expect(workbenchText).not.toContain(zh['admin.gap.B-05'])
    root2.unmount()
    host2.remove()
  })

  test('支付渠道配置 / 商品配置 / 货币汇率三页挂载冒烟', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { createUnavailableAdminPorts } = await import('../api/unavailable-ports')
    const { AdminPage } = await import('./admin-page')
    const zh = (await import('../messages/zh-CN')).default

    await initI18n()
    await changeLocale('zh-CN')

    const cases: Array<[string, string, string | null]> = [
      ['/admin/payment-channels', zh['admin.config.payment-channels.title'], null],
      ['/admin/payment-products', zh['admin.config.payment-products.title'], zh['admin.gap.paymentProductsRead']],
      ['/admin/payment-settings', zh['admin.config.payment-settings.title'], null],
    ]
    const ports = createUnavailableAdminPorts()
    for (const [path, title, gapText] of cases) {
      const host = win.document.createElement('div')
      win.document.body.appendChild(host)
      const root = createRoot(host as unknown as HTMLDivElement)
      await act(async () => {
        root.render(
          createElement(
            DeviceProvider,
            { ports: createFakeDevicePorts() },
            createElement(MemoryRouter, { initialEntries: [path] }, createElement(AdminPage, { ports })),
          ),
        )
      })
      await act(async () => {
        await Promise.resolve()
        await Promise.resolve()
      })
      const text = win.document.body.textContent ?? ''
      expect(text).toContain(title)
      if (gapText !== null) expect(text).toContain(gapText)
      root.unmount()
      host.remove()
    }
  })
})
