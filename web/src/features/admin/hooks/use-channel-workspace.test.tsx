import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AdminPorts } from '../model/ports'
import type { useChannelWorkspace } from './use-channel-workspace'

/**
 * `use-channel-workspace` 窄测：一次加载渠道 / 模型 / 健康 / 协议（不轮询）、
 * 写动作成功刷新、写失败分类化回执不伪造成功、导出经设备端口下载。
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
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

type Controller = ReturnType<typeof useChannelWorkspace>
type ReactModule = typeof import('react')

let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: typeof import('react-dom/client')['createRoot']
let DeviceProvider: typeof import('@/shared/device/device-context')['DeviceProvider']
let createFakeDevicePorts: typeof import('@/foundation/device')['createFakeDevicePorts']
let createUnavailableAdminPorts: typeof import('../api/unavailable-ports')['createUnavailableAdminPorts']
let useChannelWorkspaceHook: typeof useChannelWorkspace

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ useChannelWorkspace: useChannelWorkspaceHook } = await import('./use-channel-workspace'))
})

const CHANNEL_ROW = {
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
}

const MODEL_ROW = {
  id: 'm1',
  channelId: 'c1',
  channelName: 'Primary',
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

async function renderHook(ports: AdminPorts, onChanged?: () => void) {
  const probe: { current: Controller | null } = { current: null }
  function Harness() {
    probe.current = useChannelWorkspaceHook(ports, onChanged)
    return null
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        DeviceProvider,
        { ports: createFakeDevicePorts() },
        createElement(Harness),
      ),
    )
  })
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })
  return {
    get: () => {
      if (!probe.current) throw new Error('hook not mounted')
      return probe.current
    },
    unmount: () => {
      root.unmount()
      host.remove()
    },
  }
}

describe('useChannelWorkspace：加载与写动作', () => {
  test('进入页面一次读取渠道 / 模型 / 健康 / 协议，写成功后刷新并通知', async () => {
    let channelReads = 0
    let modelReads = 0
    let healthReads = 0
    let changed = 0
    const created: unknown[] = []
    const base = createUnavailableAdminPorts()
    const ports: AdminPorts = {
      ...base,
      listChannels: async () => {
        channelReads += 1
        return { rows: [CHANNEL_ROW], total: 1, page: 1 }
      },
      listModels: async () => {
        modelReads += 1
        return { rows: [MODEL_ROW], total: 1, page: 1 }
      },
      listChannelHealth: async () => {
        healthReads += 1
        return []
      },
      listChannelModelHealth: async () => [],
      listProtocols: async () => [],
      createChannel: async (input) => {
        created.push(input)
        return { ok: true, key: 'c2', revision: 1 }
      },
    }
    const harness = await renderHook(ports, () => {
      changed += 1
    })
    expect(harness.get().channels).toHaveLength(1)
    expect(harness.get().channels[0]?.name).toBe('Primary')
    expect(harness.get().models).toHaveLength(1)
    expect(harness.get().models[0]?.displayName).toBe('GPT X')
    expect(channelReads).toBe(1)
    expect(modelReads).toBe(1)
    expect(healthReads).toBe(1)

    let result = null as Awaited<ReturnType<Controller['createChannel']>> | null
    await act(async () => {
      result = await harness.get().createChannel({
        name: 'Secondary',
        baseUrl: 'https://second.test',
        apiFormat: 'openai',
        concurrencyLimit: 4,
        enabled: true,
        proxyUrl: '',
        modelsJson: '',
        apiKey: 'sk-test',
        secretKey: '',
      })
    })
    expect(result?.ok).toBe(true)
    expect(created).toHaveLength(1)
    expect(channelReads).toBe(2)
    expect(changed).toBe(1)
    harness.unmount()
  })

  test('写失败返回分类化 kind 与 message，不刷新、不通知', async () => {
    let changed = 0
    const base = createUnavailableAdminPorts()
    const ports: AdminPorts = {
      ...base,
      listChannels: async () => ({ rows: [], total: 0, page: 1 }),
      listModels: async () => ({ rows: [], total: 0, page: 1 }),
      listChannelHealth: async () => [],
      listChannelModelHealth: async () => [],
      listProtocols: async () => [],
      createChannel: async () => {
        throw Object.assign(new Error('name exists'), { kind: 'conflict' })
      },
    }
    const harness = await renderHook(ports, () => {
      changed += 1
    })
    let result = null as Awaited<ReturnType<Controller['createChannel']>> | null
    await act(async () => {
      result = await harness.get().createChannel({
        name: 'Dup',
        baseUrl: 'https://dup.test',
        apiFormat: 'openai',
        concurrencyLimit: 1,
        enabled: true,
        proxyUrl: '',
        modelsJson: '',
        apiKey: 'sk-test',
        secretKey: '',
      })
    })
    expect(result).toEqual({ ok: false, kind: 'conflict', message: 'name exists' })
    expect(changed).toBe(0)
    harness.unmount()
  })

  test('导出经设备端口下载；非法导入 JSON 返回分类化 invalid', async () => {
    const base = createUnavailableAdminPorts()
    const ports: AdminPorts = {
      ...base,
      listChannels: async () => ({ rows: [], total: 0, page: 1 }),
      listModels: async () => ({ rows: [], total: 0, page: 1 }),
      listChannelHealth: async () => [],
      listChannelModelHealth: async () => [],
      listProtocols: async () => [],
      exportChannelsConfig: async () =>
        new Blob([JSON.stringify({ channels: [{ name: 'A' }] })], { type: 'application/json' }),
    }
    const harness = await renderHook(ports)
    let exported = null as Awaited<ReturnType<Controller['exportChannels']>> | null
    await act(async () => {
      exported = await harness.get().exportChannels()
    })
    expect(exported).toMatchObject({ ok: true, count: 1 })
    if (exported && exported.ok) {
      harness.get().downloadExport(exported.blob, 'channels.json')
    }

    let preview = null as Awaited<ReturnType<Controller['inspectImportFile']>> | null
    await act(async () => {
      preview = await harness.get().inspectImportFile(new File(['not-json'], 'bad.json'))
    })
    expect(preview).toMatchObject({ ok: false, kind: 'invalid' })
    expect(typeof (preview as unknown as { message: string }).message).toBe('string')
    harness.unmount()
  })
})
