import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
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

async function mount(ports: AdminPorts, initialView: 'channels' | 'models' = 'channels') {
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
})
