import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts, AdminWriteResult } from '../model/ports'
import type {
  AdminPlatformStorageConfig,
  AdminPlatformStorageDraft,
  AdminPlatformStorageProbe,
} from '../model/types'

/**
 * 平台存储管理面挂载回归：
 * - C1：CDN 鉴权下拉含「未配置」空值选项（对齐后端 `""` 合法取值）；
 * - C2：草稿校验纯函数接入 save / test——非法草稿前端拦截，字段错误就近标注并建立 aria 关联，
 *   不调用保存 / 自检端口；合法草稿方可提交，保存携带当前 revision 做 CAS。
 * 不接真实后端；端口以注入 fake 覆盖。
 */

const win = new Window({ url: 'http://localhost:5274/admin/settings/platform-storage' })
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
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
// Radix 内部经 EventTarget.prototype 取原生监听；happy-dom 元素不在 bun EventTarget 原型链上，
// 把全局 EventTarget 对齐到 happy-dom，避免 Select 弹层 aria-hidden 注册监听时报 ERR_INVALID_THIS。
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

class StubMutationObserver {
  observe() {}
  disconnect() {}
  unobserve() {}
}
scope.MutationObserver = (win.MutationObserver ?? StubMutationObserver) as unknown as typeof MutationObserver

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
})

let _act: typeof import('react')['act']
let _createElement: typeof import('react')['createElement']
let _StrictMode: typeof import('react')['StrictMode']
let _createRoot: typeof import('react-dom/client')['createRoot']
let DeviceProvider: typeof import('@/shared/device/device-context')['DeviceProvider']
let createFakeDevicePorts: typeof import('@/foundation/device')['createFakeDevicePorts']
let createUnavailableAdminPorts: typeof import('../api/unavailable-ports')['createUnavailableAdminPorts']
let PlatformStoragePane: typeof import('./platform-storage-pane')['PlatformStoragePane']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  _StrictMode = react.StrictMode
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ PlatformStoragePane } = await import('./platform-storage-pane'))
})

const CONFIG: AdminPlatformStorageConfig = {
  driver: 'aliyun',
  bucket: 'my-bucket',
  endpoint: '',
  region: '',
  pathPrefix: '',
  publicBaseURL: '',
  cdnBaseURL: '',
  cdnAuthMode: '',
  requireCDN: false,
  allowPrivateProxy: false,
  pathStyle: false,
  s3Preset: '',
  hasAccessKeySecret: false,
  hasSessionToken: false,
  testedDigest: '',
  testedAt: '',
  revision: 4,
  updatedBy: '',
  updatedAt: '',
}

interface FakeState {
  getCalls: number
  saveCalls: Array<[AdminPlatformStorageDraft, number]>
  probeCalls: AdminPlatformStorageDraft[]
  config: AdminPlatformStorageConfig
  saveResult: AdminWriteResult
  probeResult: AdminPlatformStorageProbe
}

async function mount(fake: Partial<FakeState> = {}, strict = false) {
  const device = createFakeDevicePorts()
  const state: FakeState = {
    getCalls: 0,
    saveCalls: [],
    probeCalls: [],
    config: CONFIG,
    saveResult: { ok: true, key: 'platform-storage', revision: 5 },
    probeResult: { ok: true, reason: 'ok', message: '', digest: 'digest', bytes: 12, testedAt: '' },
    ...fake,
  }
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    getPlatformStorageConfig: async () => {
      state.getCalls += 1
      return state.config
    },
    savePlatformStorageConfig: async (draft: AdminPlatformStorageDraft, expectedRevision: number) => {
      state.saveCalls.push([draft, expectedRevision])
      return state.saveResult
    },
    testPlatformStorageConfig: async (draft: AdminPlatformStorageDraft) => {
      state.probeCalls.push(draft)
      return state.probeResult
    },
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const pane: ReactElement = _createElement(PlatformStoragePane, { ports })
  await _act(async () => {
    root.render(
      _createElement(
        DeviceProvider,
        { ports: device },
        strict ? _createElement(_StrictMode, null, pane) : pane,
      ),
    )
  })
  const flush = async () => {
    await _act(async () => {
      for (let i = 0; i < 8; i += 1) await Promise.resolve()
    })
  }
  await flush()

  const click = async (target: unknown) => {
    await _act(async () => {
      ;(target as HTMLElement).dispatchEvent(
        new win.MouseEvent('click', { bubbles: true }) as unknown as Event,
      )
    })
    await flush()
  }
  const setInputValue = async (input: HTMLInputElement, value: string) => {
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
    await _act(async () => {
      setter.call(input, value)
      input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }
  const buttonByText = (text: string) =>
    Array.from(win.document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes(text),
    ) as HTMLButtonElement | undefined
  const inputById = (id: string) =>
    win.document.querySelector(`#${id}`) as unknown as HTMLInputElement | null
  const errorById = (id: string) =>
    win.document.querySelector(`#${id}`)?.textContent?.trim() ?? null

  return {
    state,
    click,
    setInputValue,
    buttonByText,
    inputById,
    errorById,
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

async function loadMessages() {
  return (await import('../messages/zh-CN')).default
}

describe('PlatformStoragePane 交互', () => {
  test('C1：CDN 鉴权下拉含「未配置」空值选项', async () => {
    const zh = await loadMessages()
    const view = await mount({ config: { ...CONFIG, driver: 'local', cdnAuthMode: '' } })
    try {
      const label = zh['admin.platformStorage.cdnAuthMode']
      const trigger = Array.from(win.document.querySelectorAll('button')).find(
        (button) => button.getAttribute('aria-label') === label,
      )
      expect(trigger).not.toBeUndefined()

      await view.click(trigger)
      const options = () => Array.from(win.document.querySelectorAll('[role="option"]'))
      const byLabel = (text: string) =>
        options().find((item) => item.textContent?.trim() === text)
      expect(byLabel(zh['admin.platformStorage.cdnAuthMode.none'])).not.toBeUndefined()
      expect(byLabel(zh['admin.platformStorage.cdnAuthMode.public'])).not.toBeUndefined()
      expect(byLabel(zh['admin.platformStorage.cdnAuthMode.qiniu'])).not.toBeUndefined()
    } finally {
      await view.cleanup()
    }
  })

  test('C2：非法草稿拦截保存与自检，字段错误就近标注且不调用端口', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      // 远端驱动缺 endpoint、全新配置缺 AKID：两条字段错误同时落位并建立 aria 关联。
      expect(view.errorById('ps-endpoint-error')).toBe(zh['admin.platformStorage.error.empty'])
      expect(view.errorById('ps-access-key-id-error')).toBe(zh['admin.platformStorage.error.akid_required'])
      const endpoint = view.inputById('ps-endpoint')!
      const akid = view.inputById('ps-access-key-id')!
      expect(endpoint.getAttribute('aria-invalid')).toBe('true')
      expect(endpoint.getAttribute('aria-describedby')).toBe('ps-endpoint-error')
      expect(akid.getAttribute('aria-invalid')).toBe('true')
      expect(akid.getAttribute('aria-describedby')).toBe('ps-access-key-id-error')

      await view.click(view.buttonByText(zh['admin.platformStorage.save'])!)
      expect(view.state.saveCalls).toHaveLength(0)
      await view.click(view.buttonByText(zh['admin.platformStorage.probe'])!)
      expect(view.state.probeCalls).toHaveLength(0)
      expect(win.document.body.textContent).toContain(zh['admin.platformStorage.notice.invalid'])
    } finally {
      await view.cleanup()
    }
  })

  test('C2：合法草稿可自检与保存，保存携带当前 revision 做 CAS', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      await view.setInputValue(view.inputById('ps-endpoint')!, 'https://oss.example.com')
      await view.setInputValue(view.inputById('ps-access-key-id')!, 'ak-id-1')

      // 错误清除：错误文本节点不再渲染。
      expect(view.errorById('ps-endpoint-error')).toBeNull()
      expect(view.errorById('ps-access-key-id-error')).toBeNull()

      await view.click(view.buttonByText(zh['admin.platformStorage.probe'])!)
      expect(view.state.probeCalls).toHaveLength(1)

      await view.click(view.buttonByText(zh['admin.platformStorage.save'])!)
      expect(view.state.saveCalls).toHaveLength(1)
      const [draft, expectedRevision] = view.state.saveCalls[0]!
      expect(expectedRevision).toBe(4)
      expect(draft.endpoint).toBe('https://oss.example.com')
      expect(draft.accessKeyID).toBe('ak-id-1')
    } finally {
      await view.cleanup()
    }
  })

  test('C3：按驱动条件显隐字段，页脚展示保存时间与更新人', async () => {
    const zh = await loadMessages()
    const volcConfig: AdminPlatformStorageConfig = {
      ...CONFIG,
      driver: 'volcengine',
      endpoint: 'https://tos-cn-beijing.example.com',
      updatedAt: '2026-12-27T10:00:00Z',
      updatedBy: 'admin@example.com',
    }
    const view = await mount({ config: volcConfig })
    try {
      // volcengine 不落 session token：令牌字段不渲染；保存时间 / 更新人在页脚可见。
      expect(view.inputById('ps-session-token')).toBeNull()
      expect(win.document.body.textContent).toContain('admin@example.com')
    } finally {
      await view.cleanup()
    }

    const localConfig: AdminPlatformStorageConfig = {
      ...CONFIG,
      driver: 'local',
      endpoint: '',
      bucket: '',
      region: '',
    }
    const local = await mount({ config: localConfig })
    try {
      // local 不渲染远端位置与凭据字段；公开访问地址必填错误就近标注；未保存配置落占位文案。
      expect(local.inputById('ps-bucket')).toBeNull()
      expect(local.inputById('ps-access-key-id')).toBeNull()
      expect(local.errorById('ps-public-url-error')).toBe(zh['admin.platformStorage.error.empty'])
      expect(win.document.body.textContent).toContain(zh['admin.platformStorage.notSaved'])
    } finally {
      await local.cleanup()
    }
  })
})
