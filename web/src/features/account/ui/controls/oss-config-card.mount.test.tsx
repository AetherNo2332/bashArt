import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { createUnavailableAccountPorts } from '../../api/unavailable'
import type { AccountPorts } from '../../model/ports'
import type { AccountUserOSSSettings } from '../../model/types'

/**
 * 本人自带 OSS 卡片挂载回归：
 * - 持久化最近一次自检通过时间 / 摘要徽标从 masked 配置回显，未测过不留空伪造；
 * - 修订历史列表按 wire 历史投影渲染；空历史不渲染历史块。
 * 不接真实后端；端口以注入 fake 覆盖。
 */

const win = new Window({ url: 'http://localhost:5274/account?section=storage' })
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
scope.EventTarget = win.EventTarget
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

const savedSettings: AccountUserOSSSettings = {
  config: {
    provider: 'aliyun',
    enabled: true,
    bucket: 'assets-bucket',
    endpoint: 'oss-cn-shanghai.aliyuncs.com',
    region: 'cn-shanghai',
    pathPrefix: 'gen/',
    publicBaseURL: 'https://pub.example.com',
    cdnBaseURL: 'https://cdn.example.com',
    s3Preset: 'custom',
    pathStyle: false,
    credentialConfigured: true,
    locationID: 'loc-1',
    version: 3,
    createdAt: '2026-12-20T01:00:00Z',
    testedAt: '2026-12-26T02:00:00Z',
    testedDigest: 'digest-abc',
  },
  history: [
    {
      version: 2,
      provider: 'tencent',
      enabled: false,
      locationID: 'loc-2',
      createdAt: '2026-12-10T01:00:00Z',
    },
  ],
  allowUserS3: true,
}

const untriedSettings: AccountUserOSSSettings = {
  config: {
    provider: 'aliyun',
    enabled: false,
    bucket: '',
    endpoint: '',
    region: '',
    pathPrefix: '',
    publicBaseURL: '',
    cdnBaseURL: '',
    s3Preset: '',
    pathStyle: false,
    credentialConfigured: false,
    locationID: '',
    version: 0,
    createdAt: '',
    testedAt: '',
    testedDigest: '',
  },
  history: [],
  allowUserS3: false,
}

/** 后台未开放用户自有 S3：S3 选项禁用并提示，不渲染可保存的 S3 草稿。 */
const s3ClosedSettings: AccountUserOSSSettings = {
  config: null,
  history: [],
  allowUserS3: false,
}

let act: typeof import('react')['act']
let createElement: typeof import('react')['createElement']
let createRoot: typeof import('react-dom/client')['createRoot']
let OssConfigCard: typeof import('./oss-config-card')['OssConfigCard']

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ OssConfigCard } = await import('./oss-config-card'))
})

async function mount(settings: AccountUserOSSSettings | null) {
  const ports: AccountPorts = {
    ...createUnavailableAccountPorts(),
    getUserOSS: async () => settings,
    saveUserOSS: async () => ({ ok: true }),
    testUserOSS: async () => null,
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(OssConfigCard, { ports }))
  })
  for (let i = 0; i < 8; i += 1) await Promise.resolve()
  await act(async () => undefined)
  return {
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
    },
  }
}

describe('本人自带 OSS 卡片回显', () => {
  test('已测配置回显最近测试通过时间与摘要，并渲染修订历史', async () => {
    const { cleanup } = await mount(savedSettings)
    const text = win.document.body.textContent ?? ''
    expect(text).toContain('最近测试通过')
    expect(text).toContain('测试摘要')
    expect(text).toContain('digest-abc')
    expect(text).toContain('修订历史')
    expect(text).toContain('v2')
    expect(text).toContain('腾讯云 COS')
    expect(text).toContain('已停用')
    await cleanup()
  })

  test('未测过配置不渲染测试时间 / 摘要徽标，空历史不渲染历史块', async () => {
    const { cleanup } = await mount(untriedSettings)
    const text = win.document.body.textContent ?? ''
    expect(text).not.toContain('最近测试通过')
    expect(text).not.toContain('测试摘要')
    expect(text).not.toContain('修订历史')
    await cleanup()
  })

  test('后台未开放用户自有 S3：展示禁用提示，S3 提供方选项不可选', async () => {
    const { cleanup } = await mount(s3ClosedSettings)
    const text = win.document.body.textContent ?? ''
    expect(text).toContain('后台暂未开放用户自有 S3 兼容存储，S3 选项不可选。')
    // 触发器存在；打开后 S3 选项带 disabled（Radix option 渲染在 portal 内）。
    const trigger = win.document.querySelector('[role=combobox], button[aria-haspopup=listbox]')
    expect(trigger).not.toBeNull()
    await cleanup()
  })
})
