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
      '/admin/settings',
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

    // F 组的 agent 缺口文案改由 SettingsCenter 切到 Agent 项时验证（见 settings-center.mount.test.tsx）。
    const missing: Array<[string, string]> = [
      ['/admin/skills', zh['admin.gap.B-05']],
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
      listChannels: async () => ({
        rows: [
          {
            id: 'c1',
            name: 'Primary',
            baseUrl: 'https://example.test',
            apiFormat: 'openai',
            concurrencyLimit: 8,
            proxyUrl: '',
            catalogProviderId: '',
            enabled: true,
            sortOrder: 1,
            revision: 1,
            time: '2026-12-20T10:00:00Z',
          },
        ],
        total: 1,
        page: 1,
      }),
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
    expect(channelsText).toContain(zh['admin.channelWorkspace.addChannel'])
    expect(channelsText).toContain('Primary')
    expect(channelsText).toContain(zh['admin.channelWorkspace.modelManageTitle'])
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

  test('支付工作区三视图挂载冒烟：支付渠道 / 商品配置 / 货币汇率', async () => {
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

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    const ports = createUnavailableAdminPorts()
    await act(async () => {
      root.render(
        createElement(
          DeviceProvider,
          { ports: createFakeDevicePorts() },
          createElement(
            MemoryRouter,
            { initialEntries: ['/admin/payments'] },
            createElement(AdminPage, { ports }),
          ),
        ),
      )
    })
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    const switchView = async (label: string) => {
      const button = Array.from(win.document.querySelectorAll('button')).find(
        (item) => (item.textContent ?? '').trim() === label,
      )
      expect(button).toBeTruthy()
      const clickable = button as unknown as { dispatchEvent(event: Event): boolean } | undefined
      await act(async () => {
        clickable?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
      })
      await act(async () => {
        await Promise.resolve()
        await Promise.resolve()
      })
    }
    const text = () => host.textContent ?? ''
    expect(text()).toContain(zh['admin.action.refreshPaymentChannelCatalog'])
    await switchView(zh['admin.config.payment-products.title'])
    expect(text()).toContain(zh['admin.action.createPaymentProduct'])
    await switchView(zh['admin.config.payment-settings.title'])
    expect(text()).toContain(zh['admin.action.updatePaymentSettings'])
    // 商品目录读面已接通：B-06 缺口提示不再出现（端口不可用由面板自身提示）。
    expect(text()).not.toContain(zh['admin.gap.B-06'])
    root.unmount()
    host.remove()
  })

  test('设置中心切到存储配额策略渲染面板（fake 端口返回策略快照）', async () => {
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

    const BYTES_PER_GB = 1024 ** 3
    const ports = {
      ...createUnavailableAdminPorts(),
      getStorageQuotaPolicy: async () => ({
        policy: {
          defaultBaseBytes: 2 * BYTES_PER_GB,
          gracePeriodDays: 7,
          dailyUploadBytes: 10 * BYTES_PER_GB,
          maxUploadBytes: 1 * BYTES_PER_GB,
          maxUserBytes: 100 * BYTES_PER_GB,
          plans: [{ planCode: 'pro', baseBytes: 20 * BYTES_PER_GB }],
          overrides: [{ userId: 'u1', baseBytes: 5 * BYTES_PER_GB, maxBytes: null }],
        },
        revision: 4,
      }),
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
            { initialEntries: ['/admin/settings'] },
            createElement(AdminPage, { ports }),
          ),
        ),
      )
    })
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    const item = host.querySelector('button[data-settings-item="storage-quota"]')
    expect(item).not.toBeNull()
    const clickable = item as unknown as { dispatchEvent(event: Event): boolean } | null
    await act(async () => {
      clickable?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    const text = host.textContent ?? ''
    expect(text).toContain(zh['admin.config.storage-quota.title'])
    expect(text).toContain(zh['admin.storageQuotaPolicy.revision'].replace('{revision}', '4'))
    expect(text).toContain(zh['admin.storageQuotaPolicy.section.scalars'])
    expect(text).toContain(zh['admin.storageQuotaPolicy.section.plans'])
    expect(text).toContain(zh['admin.storageQuotaPolicy.section.overrides'])
    expect(text).toContain(zh['admin.storageQuotaPolicy.defaultBaseGb'])
    expect(text).not.toContain(zh['admin.gap.B-06'])
    const defaultBase = host.querySelector('#sqp-default-base') as HTMLInputElement | null
    expect(defaultBase?.value).toBe('2')
    const graceDays = host.querySelector('#sqp-grace-days') as HTMLInputElement | null
    expect(graceDays?.value).toBe('7')
    const planCode = host.querySelector(
      `input[aria-label="${zh['admin.storageQuotaPolicy.planCode']}"]`,
    ) as HTMLInputElement | null
    expect(planCode?.value).toBe('pro')
    const overrideUser = host.querySelector(
      `input[aria-label="${zh['admin.storageQuotaPolicy.overrideUserId']}"]`,
    ) as HTMLInputElement | null
    expect(overrideUser?.value).toBe('u1')
    root.unmount()
    host.remove()
  })
})
