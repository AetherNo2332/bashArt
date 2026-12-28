import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ChannelWorkspaceView } from '../../model/channel-workspace'
import type { AdminPorts } from '../../model/ports'
import type { ChannelsWorkspace } from './channels-workspace'

/**
 * 渠道工作区 / 全渠道模型面板挂载回归：
 * 主路径渲染侧栏与模型管理并切到「全部模型」；列表读失败展示分类化错误与重试入口，不伪造渠道。
 */

const win = new Window({ url: 'http://localhost:5274/admin/channels' })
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
let Workspace: typeof ChannelsWorkspace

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
  ;({ ChannelsWorkspace: Workspace } = await import('./channels-workspace'))
  await initI18n()
  await changeLocale('zh-CN')
})

const CHANNEL_ROW = {
  id: 'c1',
  name: 'Primary Channel',
  baseUrl: 'https://example.test',
  apiFormat: 'openai',
  concurrencyLimit: 8,
  proxyUrl: '',
  catalogProviderId: '',
  enabled: true,
  sortOrder: 1,
  revision: 1,
  time: '2026-12-20T10:00:00Z',
}

const MODEL_ROW = {
  id: 'm1',
  channelId: 'c1',
  channelName: 'Primary Channel',
  channelEnabled: true,
  modelKey: 'gpt-x',
  providerModelKey: 'gpt-x-upstream',
  name: 'GPT X',
  scope: 'text',
  protocol: 'openai.chat',
  status: true,
  sortOrder: 1,
  revision: 1,
  unitPriceMicrocredits: 1_000_000,
  inputTokenPriceMicrocredits: 500_000,
  outputTokenPriceMicrocredits: 2_000_000,
  priceConfigured: true,
}

function portsWith(overrides: Partial<AdminPorts>): AdminPorts {
  return {
    ...createUnavailableAdminPorts(),
    listChannels: async () => ({ rows: [CHANNEL_ROW], total: 1, page: 1 }),
    listModels: async () => ({ rows: [MODEL_ROW], total: 1, page: 1 }),
    listChannelHealth: async () => [],
    listChannelModelHealth: async () => [
      {
        channelId: 'c1',
        channelName: 'Primary Channel',
        modelKey: 'gpt-x',
        requests24h: 10,
        succeeded24h: 9,
        failed24h: 1,
        successRate24h: 0.9,
        requests7d: 20,
        succeeded7d: 18,
        failed7d: 2,
        successRate7d: 0.9,
        p95LatencyMs24h: 1200,
        recentResults: [true, true, false],
        lastErrorCode: '',
        lastFailedAt: '',
        lastCalledAt: '',
      },
    ],
    listProtocols: async () => [],
    listPriceTiers: async () => [],
    ...overrides,
  }
}

async function mount(ports: AdminPorts, initialView: ChannelWorkspaceView = 'channels') {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        DeviceProvider,
        { ports: createFakeDevicePorts() },
        createElement(TooltipProvider, null, createElement(Workspace, { ports, initialView })),
      ),
    )
  })
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })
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
  })
}

async function clickEl(target: unknown) {
  const element = target as { dispatchEvent(event: Event): boolean } | null | undefined
  await act(async () => {
    element?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
  })
}

async function setInputValue(input: HTMLInputElement | null | undefined, value: string) {
  if (!input) throw new Error('input not found')
  const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
  await act(async () => {
    setter.call(input, value)
    ;(input as unknown as { dispatchEvent(event: Event): boolean }).dispatchEvent(
      new win.Event('input', { bubbles: true }) as unknown as Event,
    )
  })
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

function buttonContaining(root: ButtonQueryRoot, text: string): HTMLButtonElement | undefined {
  const found = Array.from(root.querySelectorAll('button')).find((button) =>
    (button.textContent ?? '').includes(text),
  )
  return found as unknown as HTMLButtonElement | undefined
}

const PROTOCOL = {
  id: 'openai.responses',
  name: 'OpenAI Responses',
  vendor: 'openai',
  categories: ['text'],
  scopes: ['admin.system-channel'],
  enabled: true,
  version: '1.0.0',
  description: 'Responses protocol',
}

describe('ChannelsWorkspace：渠道工作区与全渠道模型面板', () => {
  test('主路径：渲染侧栏渠道与模型管理，可切到全部模型并看到渠道列与结果计数', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const mounted = await mount(portsWith({}))
    const text = mounted.host.textContent ?? ''
    expect(text).toContain(zh['admin.channelWorkspace.viewChannels'])
    expect(text).toContain(zh['admin.channelWorkspace.viewModels'])
    expect(text).toContain('Primary Channel')
    expect(text).toContain('GPT X')
    expect(text).toContain(zh['admin.channelWorkspace.modelManageTitle'])
    expect(text).toContain(zh['admin.channelWorkspace.addChannel'])

    const modelsButton = Array.from(mounted.host.querySelectorAll('button')).find((button) =>
      (button.textContent ?? '').includes(zh['admin.channelWorkspace.viewModels']),
    )
    expect(modelsButton).toBeTruthy()
    await act(async () => {
      modelsButton?.click()
    })
    await flush()
    const modelsText = mounted.host.textContent ?? ''
    expect(modelsText).toContain(zh['admin.channelWorkspace.col.channel'])
    expect(modelsText).toContain('1 个可用 / 共 1 个模型')
    mounted.unmount()
  })

  test('失败路径：渠道列表读取失败展示分类化错误与重试，不渲染假渠道', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const mounted = await mount(
      portsWith({
        listChannels: async () => {
          throw Object.assign(new Error('backend down'), { kind: 'unavailable' })
        },
      }),
    )
    const text = mounted.host.textContent ?? ''
    expect(text).toContain(zh['admin.channelWorkspace.error.unavailable'])
    expect(text).toContain('backend down')
    expect(text).toContain(zh['admin.channelWorkspace.reloadChannels'])
    expect(text).not.toContain('Primary Channel')
    mounted.unmount()
  })

  test('批量调价：内置对话框勾选列 → 下发补丁，成功展示真实 updated 数并清空选择', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const calls: Array<{ ids: string[]; patch: Record<string, number> }> = []
    const mounted = await mount(
      portsWith({
        batchRepriceChannelModels: async (ids, patch) => {
          calls.push({ ids, patch: { ...patch } as Record<string, number> })
          return { ok: true, updated: ids.length }
        },
      }),
      'models',
    )
    try {
      const rowCheckbox = mounted.host.querySelector('input[type="checkbox"][aria-label="GPT X"]')
      await clickEl(rowCheckbox)
      await flush()
      const openButton = buttonByText(mounted.host, zh['admin.channelWorkspace.batchReprice'])
      expect(openButton).toBeTruthy()
      await clickEl(openButton)
      await flush()

      const dialog = win.document.querySelector('[role="dialog"]')
      expect(dialog).not.toBeNull()
      expect(dialog?.textContent).toContain('统一调价 · 1 个模型')
      expect(dialog?.textContent).toContain('GPT X')
      expect(dialog?.textContent).toContain('Primary Channel')
      expect(buttonByText(dialog!, '保存调价（0 个模型）')?.disabled).toBe(true)

      const toggles = dialog!.querySelectorAll('input[type="checkbox"]')
      expect(toggles.length).toBe(3)
      await clickEl(toggles[0])
      const priceInput = dialog!.querySelector(
        'input[aria-label="按次 / 按秒单价（积分）"]',
      ) as HTMLInputElement | null
      await setInputValue(priceInput, '1.5')
      await flush()
      const submit = buttonByText(dialog!, '保存调价（1 个模型）')
      expect(submit?.disabled).toBe(false)
      await clickEl(submit)
      await flush()
      await flush()

      expect(calls).toEqual([{ ids: ['m1'], patch: { unitPriceMicrocredits: 1_500_000 } }])
      expect(win.document.body.textContent).toContain('已更新 1 个模型的销售价')
      expect(mounted.host.textContent).not.toContain('已选 1 个模型')
    } finally {
      mounted.unmount()
    }
  })

  test('批量调价失败：保留分类化原因不关窗，不假成功也不清空选择', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const mounted = await mount(
      portsWith({
        batchRepriceChannelModels: async () => ({
          ok: false,
          kind: 'conflict',
          message: 'price stale',
        }),
      }),
      'models',
    )
    try {
      await clickEl(mounted.host.querySelector('input[type="checkbox"][aria-label="GPT X"]'))
      await flush()
      await clickEl(buttonByText(mounted.host, zh['admin.channelWorkspace.batchReprice']))
      await flush()
      const dialog = win.document.querySelector('[role="dialog"]')
      expect(dialog).not.toBeNull()
      await clickEl(dialog!.querySelectorAll('input[type="checkbox"]')[2])
      await setInputValue(
        dialog!.querySelector('input[aria-label="输出 Token 价（积分 / 百万 Token）"]') as HTMLInputElement | null,
        '-1',
      )
      await flush()
      expect(dialog?.textContent).toContain('价格不能为负数')
      await setInputValue(
        dialog!.querySelector('input[aria-label="输出 Token 价（积分 / 百万 Token）"]') as HTMLInputElement | null,
        '9',
      )
      await flush()
      await clickEl(buttonByText(dialog!, '保存调价（1 个模型）'))
      await flush()

      expect(win.document.body.textContent).toContain(zh['admin.channelWorkspace.error.conflict'])
      expect(win.document.body.textContent).toContain('price stale')
      expect(win.document.body.textContent).not.toContain('已更新')
      expect(win.document.querySelector('[role="dialog"]')?.textContent).toContain('统一调价 · 1 个模型')
      expect(mounted.host.textContent).toContain('已选 1 个模型')
    } finally {
      mounted.unmount()
    }
  })

  test('批量修改协议：选择目录协议提交，成功展示 updated 数并清空选择', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const calls: Array<{ ids: string[]; protocol: string }> = []
    const mounted = await mount(
      portsWith({
        listProtocols: async () => [PROTOCOL],
        batchUpdateChannelModelProtocol: async (ids, protocol) => {
          calls.push({ ids, protocol })
          return { ok: true, updated: ids.length }
        },
      }),
      'models',
    )
    try {
      await clickEl(mounted.host.querySelector('input[type="checkbox"][aria-label="GPT X"]'))
      await flush()
      await clickEl(buttonByText(mounted.host, zh['admin.channelWorkspace.batchProtocol']))
      await flush()
      const dialog = win.document.querySelector('[role="dialog"]')
      expect(dialog).not.toBeNull()
      expect(dialog?.textContent).toContain('修改调用协议 · 1 个模型')
      expect(dialog?.textContent).toContain('Responses protocol')
      expect(buttonByText(dialog!, '保存协议')?.disabled).toBe(true)

      await clickEl(buttonContaining(dialog!, 'OpenAI Responses'))
      await flush()
      const submit = buttonByText(dialog!, '保存协议')
      expect(submit?.disabled).toBe(false)
      await clickEl(submit)
      await flush()
      await flush()

      expect(calls).toEqual([{ ids: ['m1'], protocol: 'openai.responses' }])
      expect(win.document.body.textContent).toContain('已修改 1 个模型的调用协议')
      expect(mounted.host.textContent).not.toContain('已选 1 个模型')
    } finally {
      mounted.unmount()
    }
  })

  test('批量修改协议失败：保留分类化原因不关窗；协议目录加载失败显示分类提示与重试', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const mounted = await mount(
      portsWith({
        listProtocols: async () => [PROTOCOL],
        batchUpdateChannelModelProtocol: async () => ({
          ok: false,
          kind: 'not_found',
          message: 'protocol removed',
        }),
      }),
      'models',
    )
    try {
      await clickEl(mounted.host.querySelector('input[type="checkbox"][aria-label="GPT X"]'))
      await flush()
      await clickEl(buttonByText(mounted.host, zh['admin.channelWorkspace.batchProtocol']))
      await flush()
      let dialog = win.document.querySelector('[role="dialog"]')
      await clickEl(buttonContaining(dialog!, 'OpenAI Responses'))
      await flush()
      await clickEl(buttonByText(dialog!, '保存协议'))
      await flush()
      expect(win.document.body.textContent).toContain(zh['admin.channelWorkspace.error.not_found'])
      expect(win.document.body.textContent).toContain('protocol removed')
      expect(win.document.querySelector('[role="dialog"]')?.textContent).toContain('修改调用协议 · 1 个模型')
      expect(mounted.host.textContent).toContain('已选 1 个模型')
    } finally {
      mounted.unmount()
    }

    let protocolReads = 0
    const failing = await mount(
      portsWith({
        listProtocols: async () => {
          protocolReads += 1
          throw Object.assign(new Error('catalog down'), { kind: 'unavailable' })
        },
      }),
      'models',
    )
    try {
      await clickEl(failing.host.querySelector('input[type="checkbox"][aria-label="GPT X"]'))
      await flush()
      await clickEl(buttonByText(failing.host, zh['admin.channelWorkspace.batchProtocol']))
      await flush()
      const dialog = win.document.querySelector('[role="dialog"]')
      expect(dialog?.textContent).toContain(zh['admin.channelWorkspace.protocolPicker.error.unavailable'])
      expect(dialog?.textContent).toContain('catalog down')
      const retry = buttonByText(dialog!, zh['admin.channelWorkspace.protocolPicker.retry'])
      expect(retry).toBeTruthy()
      const before = protocolReads
      await clickEl(retry)
      await flush()
      expect(protocolReads).toBeGreaterThan(before)
    } finally {
      failing.unmount()
    }
  })

  test('集成：切到「逻辑模型」视图渲染逻辑模型行', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const mounted = await mount(
      portsWith({
        listLogicalModels: async () => ({
          rows: [
            {
              id: 'lm1',
              code: 'logical-gpt-x',
              name: 'Logical GPT X',
              capability: 'text',
              pricePolicy: 'fixed',
              billingMode: 'per_token',
              unitPriceMicrocredits: 1_000_000,
              routeViews: [],
              activeRevisionId: '',
              revision: 1,
            },
          ],
          total: 1,
          page: 1,
        }),
      }),
    )
    try {
      const tab = Array.from(mounted.host.querySelectorAll('button')).find((button) =>
        (button.textContent ?? '').includes(zh['admin.channelWorkspace.viewLogicalModels']),
      )
      expect(tab).toBeTruthy()
      await clickEl(tab)
      await flush()
      const text = mounted.host.textContent ?? ''
      expect(text).toContain('Logical GPT X')
      expect(text).toContain('logical-gpt-x')
      expect(text).toContain(zh['admin.logicalModel.columns.model'])
    } finally {
      mounted.unmount()
    }
  })

  test('集成：点击「默认模型」按钮打开系统默认模型弹窗', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    let defaultsReads = 0
    const mounted = await mount(
      portsWith({
        getModelDefaults: async () => {
          defaultsReads += 1
          return {
            defaults: [{ capability: 'text', modelId: 'lm1', revision: 1 }],
            options: [
              { id: 'lm1', code: 'logical-gpt-x', name: 'Logical GPT X', capability: 'text', enabled: true },
            ],
          }
        },
      }),
    )
    try {
      await clickEl(buttonByText(mounted.host, zh['admin.channelWorkspace.modelDefaultsButton']))
      await flush()
      const dialog = win.document.querySelector('[role="dialog"]')
      expect(dialog).not.toBeNull()
      expect(dialog?.textContent).toContain(zh['admin.config.model-defaults.title'])
      expect(dialog?.textContent).toContain(zh['admin.modelDefaults.hint.system'])
      expect(defaultsReads).toBeGreaterThan(0)
    } finally {
      mounted.unmount()
    }
  })

  test('集成：点击「模型来源设置」按钮打开功能开放表单弹窗（含前台模型开关）', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const scopes: string[] = []
    const mounted = await mount(
      portsWith({
        getPolicySetting: async (scope) => {
          scopes.push(scope)
          return { revision: 1, frontendModelsEnabled: true }
        },
      }),
    )
    try {
      await clickEl(buttonByText(mounted.host, zh['admin.channelWorkspace.modelSourceButton']))
      await flush()
      const dialog = win.document.querySelector('[role="dialog"]')
      expect(dialog).not.toBeNull()
      expect(dialog?.textContent).toContain(zh['admin.config.features.title'])
      expect(scopes).toContain('feature_availability')
      const label = Array.from(dialog!.querySelectorAll('label')).find(
        (item) => (item.textContent ?? '').trim() === zh['admin.field.frontendModelsEnabled'],
      )
      expect(label).toBeTruthy()
      const toggle = label?.parentElement?.querySelector('[role="switch"]') as HTMLButtonElement | null
      expect(toggle).not.toBeNull()
      expect(toggle?.disabled).toBe(false)
      expect(toggle?.getAttribute('data-state')).toBe('checked')
      await clickEl(toggle)
      await flush()
      expect(toggle?.getAttribute('data-state')).toBe('unchecked')
      expect(dialog?.textContent).toContain(zh['admin.form.dirtyHint'])
    } finally {
      mounted.unmount()
    }
  })
})
