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
      '/admin/settings/agent',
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
      ['/admin/settings/ark-private-assets', zh['admin.gap.B-06']],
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

  test('/admin/settings/agent 接 agent.policy：8 个 wire 字段预填、可保存、默认技能链接可点击', async () => {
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

    // 与真实 passthroughRow 同形：wire snake_case 字段平铺 + revision。
    const policyRow = {
      max_steps_per_turn: 12,
      max_tool_calls_per_step: 8,
      max_queue_per_session: 10,
      max_queue_per_user: 20,
      max_tokens_per_step: 4096,
      max_cost_microcredits: 50000,
      context_window: 131072,
      max_read_calls_per_run: 20,
      revision: 7,
    }
    const reads: string[] = []
    const saves: Array<{
      scope: string
      draft: Record<string, unknown>
      expectedRevision: number | Record<string, number> | undefined
    }> = []
    const ports = {
      ...createUnavailableAdminPorts(),
      getPolicySetting: async (scope: string) => {
        reads.push(scope)
        return scope === 'agent.policy' ? { ...policyRow } : null
      },
      savePolicySetting: async (
        scope: string,
        draft: Record<string, unknown>,
        expectedRevision?: number | Record<string, number>,
      ) => {
        saves.push({ scope, draft: { ...draft }, expectedRevision })
        return { ok: true as const, key: scope, revision: 8 }
      },
    }

    const navigations: string[] = []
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
            { initialEntries: ['/admin/settings/agent'] },
            createElement(AdminPage, {
              ports,
              onNavigate: (to: string) => navigations.push(to),
            }),
          ),
        ),
      )
    })
    const flush = async () => {
      await act(async () => {
        for (let i = 0; i < 8; i += 1) await Promise.resolve()
      })
    }
    await flush()

    try {
      const text = host.textContent ?? ''
      expect(text).toContain(zh['admin.config.agent.title'])
      expect(text).not.toContain(zh['admin.gap.B-05'])
      expect(reads).toContain('agent.policy')
      // 两条 token 上限说明明确标注“平台上限与未声明模型兜底值”；默认技能链接可见。
      expect(text).toContain(zh['admin.config.agent.description'])
      expect(zh['admin.field.agent.maxTokensPerStep.hint']).toContain('平台上限与未声明模型兜底值')
      expect(zh['admin.field.agent.contextWindow.hint']).toContain('平台上限与未声明模型兜底值')
      expect(text).toContain(zh['admin.field.agent.maxTokensPerStep.hint'])
      expect(text).toContain(zh['admin.field.agent.contextWindow.hint'])
      expect(text).toContain(zh['admin.field.agent.contextWindow.link'])
      expect(zh['admin.field.agent.maxReadCallsPerRun.hint']).toContain('范围 1–200')
      expect(zh['admin.field.agent.maxReadCallsPerRun.hint']).toContain('默认 20')
      expect(text).toContain(zh['admin.field.agent.maxReadCallsPerRun'])
      expect(text).toContain(zh['admin.field.agent.maxReadCallsPerRun.hint'])

      // 8 个字段均为数字控件，按 AGENT_FIELDS 声明顺序渲染并由 snake_case 行值预填。
      const numberInputs = Array.from(
        host.querySelectorAll('input[inputmode="decimal"]'),
      ) as unknown as HTMLInputElement[]
      expect(numberInputs.map((input) => input.value)).toEqual([
        '12',
        '8',
        '10',
        '20',
        '4096',
        '50000',
        '131072',
        '20',
      ])
      // 旧的 6 个占位字段（switch / text / number）不再渲染。
      expect(host.querySelectorAll('input[type="checkbox"]').length).toBe(0)
      expect(host.textContent ?? '').not.toContain('slotCount')
      expect(host.textContent ?? '').not.toContain('defaultSkills')
      expect(text).not.toContain(zh['admin.field.slotCount'])
      expect(text).not.toContain(zh['admin.field.defaultSkills.placeholder'])

      // 声明式 hint link 可点击并经 onNavigate 跳到技能分类页的 Agent 默认技能 Tab。
      const link = host.querySelector('a[href="/admin/skill-curation?tab=defaults"]') as HTMLAnchorElement | null
      expect(link).not.toBeNull()
      await act(async () => {
        link?.dispatchEvent(
          new win.MouseEvent('click', { bubbles: true, cancelable: true }) as unknown as Event,
        )
      })
      await flush()
      expect(navigations).toEqual(['/admin/skill-curation?tab=defaults'])

      // 修改字段后保存：载荷保持 wire snake_case，带读到的 revision 做 CAS。
      const firstInput = numberInputs[0]!
      const readCallsInput = numberInputs[7]!
      const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
      await act(async () => {
        setter.call(firstInput, '20')
        firstInput.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      await act(async () => {
        setter.call(readCallsInput, '50')
        readCallsInput.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      await flush()

      const saveButton = Array.from(host.querySelectorAll('button')).find(
        (button) => button.textContent?.trim() === zh['admin.common.save'],
      ) as HTMLButtonElement | undefined
      expect(saveButton).toBeDefined()
      expect(saveButton?.disabled).toBe(false)
      await act(async () => {
        saveButton?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
      })
      await flush()

      expect(saves).toHaveLength(1)
      expect(saves[0]?.scope).toBe('agent.policy')
      expect(saves[0]?.expectedRevision).toBe(7)
      expect(saves[0]?.draft).toEqual({
        max_steps_per_turn: 20,
        max_tool_calls_per_step: 8,
        max_queue_per_session: 10,
        max_queue_per_user: 20,
        max_tokens_per_step: 4096,
        max_cost_microcredits: 50000,
        context_window: 131072,
        max_read_calls_per_run: 50,
      })
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('/admin/settings/agent 旧 4 字段 agent.policy 行：新增 4 字段留空可保存且不下发缺省键', async () => {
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

    // 已落库的旧 agent.policy：只有 4 个基础字段，4 个新字段缺失（= 0，后端回落内置默认）。
    const legacyRow = {
      max_steps_per_turn: 12,
      max_tool_calls_per_step: 8,
      max_queue_per_session: 10,
      max_queue_per_user: 20,
      revision: 3,
    }
    const saves: Array<{
      scope: string
      draft: Record<string, unknown>
      expectedRevision: number | Record<string, number> | undefined
    }> = []
    const ports = {
      ...createUnavailableAdminPorts(),
      getPolicySetting: async (scope: string) =>
        scope === 'agent.policy' ? { ...legacyRow } : null,
      savePolicySetting: async (
        scope: string,
        draft: Record<string, unknown>,
        expectedRevision?: number | Record<string, number>,
      ) => {
        saves.push({ scope, draft: { ...draft }, expectedRevision })
        return { ok: true as const, key: scope, revision: 4 }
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
            { initialEntries: ['/admin/settings/agent'] },
            createElement(AdminPage, { ports }),
          ),
        ),
      )
    })
    const flush = async () => {
      await act(async () => {
        for (let i = 0; i < 8; i += 1) await Promise.resolve()
      })
    }
    await flush()

    const numberInputs = () =>
      Array.from(host.querySelectorAll('input[inputmode="decimal"]')) as unknown as HTMLInputElement[]
    const saveButton = () =>
      Array.from(host.querySelectorAll('button')).find(
        (button) => button.textContent?.trim() === zh['admin.common.save'],
      ) as HTMLButtonElement | undefined
    const setInput = async (input: HTMLInputElement, value: string) => {
      const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
      await act(async () => {
        setter.call(input, value)
        input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      await flush()
    }
    const clickSave = async () => {
      const button = saveButton()
      expect(button).toBeDefined()
      expect(button?.disabled).toBe(false)
      await act(async () => {
        button?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
      })
      await flush()
    }

    try {
      // 缺失的 4 个新字段留空但不判 invalid，8 个输入仍全部渲染。
      expect(numberInputs().map((input) => input.value)).toEqual([
        '12',
        '8',
        '10',
        '20',
        '',
        '',
        '',
        '',
      ])
      expect(host.textContent ?? '').not.toContain(zh['admin.error.invalid'])

      // 直接保存旧行：只下发既有 4 键（改了一键），缺失的 3 键不写入 payload，revision 照常 CAS。
      await setInput(numberInputs()[0]!, '20')
      await clickSave()
      expect(saves).toHaveLength(1)
      expect(saves[0]?.scope).toBe('agent.policy')
      expect(saves[0]?.expectedRevision).toBe(3)
      expect(saves[0]?.draft).toEqual({
        max_steps_per_turn: 20,
        max_tool_calls_per_step: 8,
        max_queue_per_session: 10,
        max_queue_per_user: 20,
      })
      for (const omitted of [
        'max_tokens_per_step',
        'max_cost_microcredits',
        'context_window',
        'max_read_calls_per_run',
      ]) {
        expect(saves[0]?.draft).not.toHaveProperty(omitted)
      }
      expect(host.textContent ?? '').toContain(zh['admin.form.saveSuccess'])

      // 已保存的 allowEmpty 字段被显式清空时同样不下发该键，由后端回落默认。
      await setInput(numberInputs()[3]!, '')
      expect(host.textContent ?? '').not.toContain(zh['admin.error.invalid'])
      await clickSave()
      expect(saves).toHaveLength(2)
      expect(saves[1]?.draft).toEqual({
        max_steps_per_turn: 12,
        max_tool_calls_per_step: 8,
        max_queue_per_session: 10,
      })
      expect(saves[1]?.draft).not.toHaveProperty('max_queue_per_user')
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('/admin/settings/agent 旧 7 字段 agent.policy 行：max_read_calls_per_run 留空显示且不下发 0，可填整数保存', async () => {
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

    // 已落库的旧 7 字段 agent.policy：第 8 字段缺省（后端回落默认 20），读回时应留空而不是显示 0。
    const legacyRow = {
      max_steps_per_turn: 12,
      max_tool_calls_per_step: 8,
      max_queue_per_session: 10,
      max_queue_per_user: 20,
      max_tokens_per_step: 4096,
      max_cost_microcredits: 50000,
      context_window: 131072,
      revision: 11,
    }
    const saves: Array<{
      scope: string
      draft: Record<string, unknown>
      expectedRevision: number | Record<string, number> | undefined
    }> = []
    const ports = {
      ...createUnavailableAdminPorts(),
      getPolicySetting: async (scope: string) =>
        scope === 'agent.policy' ? { ...legacyRow } : null,
      savePolicySetting: async (
        scope: string,
        draft: Record<string, unknown>,
        expectedRevision?: number | Record<string, number>,
      ) => {
        saves.push({ scope, draft: { ...draft }, expectedRevision })
        Object.assign(legacyRow, draft, { revision: legacyRow.revision + 1 })
        return { ok: true as const, key: scope, revision: legacyRow.revision }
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
            { initialEntries: ['/admin/settings/agent'] },
            createElement(AdminPage, { ports }),
          ),
        ),
      )
    })
    const flush = async () => {
      await act(async () => {
        for (let i = 0; i < 8; i += 1) await Promise.resolve()
      })
    }
    await flush()

    const numberInputs = () =>
      Array.from(host.querySelectorAll('input[inputmode="decimal"]')) as unknown as HTMLInputElement[]
    const saveButton = () =>
      Array.from(host.querySelectorAll('button')).find(
        (button) => button.textContent?.trim() === zh['admin.common.save'],
      ) as HTMLButtonElement | undefined
    const setInput = async (input: HTMLInputElement, value: string) => {
      const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
      await act(async () => {
        setter.call(input, value)
        input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      await flush()
    }
    const clickSave = async () => {
      const button = saveButton()
      expect(button).toBeDefined()
      expect(button?.disabled).toBe(false)
      await act(async () => {
        button?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
      })
      await flush()
    }

    try {
      // 第 8 字段留空（不是 0），标签与范围 / 默认值提示可见，整份草稿不判 invalid。
      expect(numberInputs().map((input) => input.value)).toEqual([
        '12',
        '8',
        '10',
        '20',
        '4096',
        '50000',
        '131072',
        '',
      ])
      const text = host.textContent ?? ''
      expect(text).toContain(zh['admin.field.agent.maxReadCallsPerRun'])
      expect(text).toContain(zh['admin.field.agent.maxReadCallsPerRun.hint'])
      expect(text).not.toContain(zh['admin.error.invalid'])
      expect(text).not.toContain(zh['admin.error.range'])

      // 修改旧 7 字段行已有字段后保存：max_read_calls_per_run 不下发（不写 0），由后端回落默认 20。
      expect(saveButton()?.disabled).toBe(true)
      await setInput(numberInputs()[0]!, '13')
      await clickSave()
      expect(saves).toHaveLength(1)
      expect(saves[0]?.scope).toBe('agent.policy')
      expect(saves[0]?.expectedRevision).toBe(11)
      expect(saves[0]?.draft).toEqual({
        max_steps_per_turn: 13,
        max_tool_calls_per_step: 8,
        max_queue_per_session: 10,
        max_queue_per_user: 20,
        max_tokens_per_step: 4096,
        max_cost_microcredits: 50000,
        context_window: 131072,
      })
      expect(saves[0]?.draft).not.toHaveProperty('max_read_calls_per_run')
      expect(Object.values(saves[0]?.draft ?? {})).not.toContain(0)
      expect(host.textContent ?? '').toContain(zh['admin.form.saveSuccess'])

      // 小数 / 非整数被校验拦截：显示错误且不提交；改成整数 50 后可保存并进入 wire 载荷。
      await setInput(numberInputs()[7]!, '20.5')
      expect(host.textContent ?? '').toContain(zh['admin.error.invalid'])
      await clickSave()
      expect(saves).toHaveLength(1)

      await setInput(numberInputs()[7]!, '50')
      expect(host.textContent ?? '').not.toContain(zh['admin.error.invalid'])
      await clickSave()
      expect(saves).toHaveLength(2)
      expect(saves[1]?.scope).toBe('agent.policy')
      expect(saves[1]?.expectedRevision).toBe(12)
      expect(saves[1]?.draft).toEqual({
        max_steps_per_turn: 13,
        max_tool_calls_per_step: 8,
        max_queue_per_session: 10,
        max_queue_per_user: 20,
        max_tokens_per_step: 4096,
        max_cost_microcredits: 50000,
        context_window: 131072,
        max_read_calls_per_run: 50,
      })
    } finally {
      await act(async () => {
        root.unmount()
      })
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

  test('支付渠道配置 / 商品配置 / 货币汇率 / 逻辑模型目录挂载冒烟', async () => {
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
      ['/admin/payment-products', zh['admin.config.payment-products.title'], null],
      ['/admin/payment-settings', zh['admin.config.payment-settings.title'], null],
      ['/admin/logical-models', zh['admin.config.logical-models.title'], null],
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
      // 商品目录读面已接通：B-06 缺口提示不再出现（端口不可用由面板自身提示）。
      if (path === '/admin/payment-products') expect(text).not.toContain(zh['admin.gap.B-06'])
      root.unmount()
      host.remove()
    }
  })

  test('/admin/settings/storage-quota 渲染存储配额策略面板（fake 端口返回策略快照）', async () => {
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
            { initialEntries: ['/admin/settings/storage-quota'] },
            createElement(AdminPage, { ports }),
          ),
        ),
      )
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
