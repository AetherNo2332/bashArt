import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts, AdminWriteResult } from '../model/ports'
import type {
  AdminPlatformStorageConfig,
  AdminPlatformStorageDraft,
  AdminPlatformStorageProbe,
} from '../model/types'
import type { PlatformStorageController } from './use-platform-storage'

/**
 * 平台存储配置 hook 的 StrictMode 挂载回归：
 * - StrictMode 挂载 → 清理 → 再挂载后，延迟返回的读轴结果仍能落地（存活标记必须在挂载时复位），
 *   就绪前不展示任何伪造基线；配置按后端 masked 投影进入草稿，凭证字段保持留空；
 * - 保存完成后重读基线（CAS 携带当前 revision），成功 Notice 保留且新基线刷新 revision / dirty；
 * - 保存冲突如实展示冲突 Notice 与后端原因，不重读、不伪造成功；
 * - 自检异步结果落地真实结论与 Notice（不伪造通过）；
 * - 读轴未接通（null）落 unavailable，不造空配置基线。
 * 不接真实后端；端口以延迟 Promise 的注入 fake 覆盖。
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
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

let _act: typeof import('react')['act']
let _createElement: typeof import('react')['createElement']
let _StrictMode: typeof import('react')['StrictMode']
let _createRoot: typeof import('react-dom/client')['createRoot']
let createUnavailableAdminPorts: typeof import('../api/unavailable-ports')['createUnavailableAdminPorts']
let usePlatformStorageHook: typeof import('./use-platform-storage')['usePlatformStorage']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  _StrictMode = react.StrictMode
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ usePlatformStorage: usePlatformStorageHook } = await import('./use-platform-storage'))
})

const CONFIG: AdminPlatformStorageConfig = {
  driver: 's3',
  bucket: 'bashart-media',
  endpoint: 'https://s3.example.test',
  region: 'us-east-1',
  pathPrefix: 'canvas',
  publicBaseURL: 'https://cdn.example.test',
  cdnBaseURL: '',
  cdnAuthMode: 'public',
  requireCDN: false,
  allowPrivateProxy: false,
  pathStyle: true,
  s3Preset: 'custom',
  hasAccessKeySecret: true,
  hasSessionToken: false,
  testedDigest: 'sha256:old-digest',
  testedAt: '2026-12-26T08:00:00Z',
  revision: 7,
  updatedBy: 'admin-1',
  updatedAt: '2026-12-26T08:00:00Z',
}

const DRAFT: AdminPlatformStorageDraft = {
  driver: CONFIG.driver,
  bucket: CONFIG.bucket,
  endpoint: CONFIG.endpoint,
  region: CONFIG.region,
  pathPrefix: CONFIG.pathPrefix,
  publicBaseURL: CONFIG.publicBaseURL,
  cdnBaseURL: CONFIG.cdnBaseURL,
  cdnAuthMode: CONFIG.cdnAuthMode,
  requireCDN: CONFIG.requireCDN,
  allowPrivateProxy: CONFIG.allowPrivateProxy,
  pathStyle: CONFIG.pathStyle,
  s3Preset: CONFIG.s3Preset,
  accessKeyID: '',
  accessKeySecret: '',
  sessionToken: '',
}

const EMPTY_DRAFT: AdminPlatformStorageDraft = {
  driver: '',
  bucket: '',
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
  accessKeyID: '',
  accessKeySecret: '',
  sessionToken: '',
}

const SAVED_CONFIG: AdminPlatformStorageConfig = {
  ...CONFIG,
  bucket: 'bashart-media-next',
  testedDigest: 'sha256:new-digest',
  testedAt: '2026-12-26T08:05:00Z',
  revision: 8,
  updatedAt: '2026-12-26T08:05:00Z',
}

interface Deferred<T> {
  promise: Promise<T>
  resolve: (value: T) => void
}

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((res) => {
    resolve = res
  })
  return { promise, resolve }
}

interface FakeState {
  getCalls: number
  pendingGets: Array<Deferred<AdminPlatformStorageConfig | null>>
  pendingSaves: Array<Deferred<AdminWriteResult>>
  pendingTests: Array<Deferred<AdminPlatformStorageProbe | null>>
  saveCalls: Array<{ draft: AdminPlatformStorageDraft; expectedRevision: number }>
  testCalls: AdminPlatformStorageDraft[]
}

function createFakePorts(state: FakeState): AdminPorts {
  return {
    ...createUnavailableAdminPorts(),
    getPlatformStorageConfig: () => {
      state.getCalls += 1
      const pending = deferred<AdminPlatformStorageConfig | null>()
      state.pendingGets.push(pending)
      return pending.promise
    },
    savePlatformStorageConfig: (draft, expectedRevision) => {
      state.saveCalls.push({ draft, expectedRevision })
      const pending = deferred<AdminWriteResult>()
      state.pendingSaves.push(pending)
      return pending.promise
    },
    testPlatformStorageConfig: (draft) => {
      state.testCalls.push(draft)
      const pending = deferred<AdminPlatformStorageProbe | null>()
      state.pendingTests.push(pending)
      return pending.promise
    },
  }
}

function Probe(props: { ports: AdminPorts; onRender: (ctrl: PlatformStorageController) => void }) {
  const ctrl = usePlatformStorageHook(props.ports)
  props.onRender(ctrl)
  return null
}

async function mountStrict() {
  const state: FakeState = {
    getCalls: 0,
    pendingGets: [],
    pendingSaves: [],
    pendingTests: [],
    saveCalls: [],
    testCalls: [],
  }
  const ports = createFakePorts(state)
  let latest: PlatformStorageController | null = null
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)

  const flush = async () => {
    await _act(async () => {
      for (let i = 0; i < 8; i += 1) await Promise.resolve()
    })
  }
  const act = async (fn: () => void) => {
    await _act(async () => {
      fn()
    })
    await flush()
  }

  const element: ReactElement = _createElement(
    _StrictMode,
    null,
    _createElement(Probe, {
      ports,
      onRender: (ctrl) => {
        latest = ctrl
      },
    }),
  )
  await _act(async () => {
    root.render(element)
  })
  await flush()

  const current = (): PlatformStorageController => {
    if (latest === null) throw new Error('usePlatformStorage probe has not rendered')
    return latest
  }

  return {
    state,
    current,
    flush,
    act,
    resolveGets: async (value: AdminPlatformStorageConfig | null) => {
      const pending = state.pendingGets.splice(0)
      expect(pending.length).toBeGreaterThan(0)
      await _act(async () => {
        for (const item of pending) item.resolve(value)
      })
      await flush()
    },
    resolveSave: async (result: AdminWriteResult) => {
      const [pending] = state.pendingSaves.splice(0)
      expect(pending).toBeDefined()
      await _act(async () => {
        pending!.resolve(result)
      })
      await flush()
    },
    resolveTest: async (result: AdminPlatformStorageProbe | null) => {
      const [pending] = state.pendingTests.splice(0)
      expect(pending).toBeDefined()
      await _act(async () => {
        pending!.resolve(result)
      })
      await flush()
    },
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('usePlatformStorage：StrictMode 挂载回归', () => {
  test('挂载 → 清理 → 再挂载后异步读轴落地真实 masked 配置；保存完成重读基线并保留成功 Notice', async () => {
    const view = await mountStrict()
    try {
      // StrictMode 挂载 → 清理 → 再挂载：读轴发起两次，且都尚未返回。
      expect(view.state.getCalls).toBe(2)
      expect(view.state.pendingGets).toHaveLength(2)
      // 读轴未完成前不得伪造任何配置基线。
      expect(view.current().status).toBe('loading')
      expect(view.current().config).toBeNull()
      expect(view.current().draft).toEqual(EMPTY_DRAFT)
      expect(view.current().notice).toBeNull()
      expect(view.current().probe).toBeNull()

      await view.resolveGets(CONFIG)

      expect(view.current().status).toBe('ready')
      expect(view.current().config).toBe(CONFIG)
      expect(view.current().draft).toEqual(DRAFT)
      expect(view.current().dirty).toBe(false)
      expect(view.current().probe).toBeNull()
      expect(view.current().notice).toBeNull()

      await view.act(() => view.current().patch('bucket', 'bashart-media-next'))
      expect(view.current().dirty).toBe(true)
      expect(view.current().draft.bucket).toBe('bashart-media-next')

      await view.act(() => view.current().save())
      expect(view.state.saveCalls).toHaveLength(1)
      expect(view.state.saveCalls[0]!.expectedRevision).toBe(7)
      expect(view.state.saveCalls[0]!.draft).toEqual({ ...DRAFT, bucket: 'bashart-media-next' })
      expect(view.state.saveCalls[0]!.draft.accessKeyID).toBe('')
      expect(view.state.saveCalls[0]!.draft.accessKeySecret).toBe('')
      expect(view.state.saveCalls[0]!.draft.sessionToken).toBe('')
      expect(view.current().saving).toBe(true)

      await view.resolveSave({ ok: true, key: 'platform_storage', revision: 8 })
      expect(view.current().saving).toBe(false)
      // 保存成功 → 重读基线；成功 Notice 不被重读清掉。
      expect(view.state.pendingGets).toHaveLength(1)
      expect(view.current().notice).toEqual({
        tone: 'info',
        messageKey: 'admin.platformStorage.notice.saveSuccess',
      })

      await view.resolveGets(SAVED_CONFIG)
      expect(view.current().status).toBe('ready')
      expect(view.current().config).toBe(SAVED_CONFIG)
      expect(view.current().draft.bucket).toBe('bashart-media-next')
      expect(view.current().dirty).toBe(false)
      expect(view.current().notice).toEqual({
        tone: 'info',
        messageKey: 'admin.platformStorage.notice.saveSuccess',
      })
    } finally {
      await view.cleanup()
    }
  })

  test('StrictMode 挂载后异步自检完成落地真实结论与 Notice', async () => {
    const view = await mountStrict()
    try {
      await view.resolveGets(CONFIG)
      expect(view.current().status).toBe('ready')

      await view.act(() => view.current().test())
      expect(view.state.testCalls).toHaveLength(1)
      expect(view.state.testCalls[0]).toEqual(DRAFT)
      expect(view.current().probing).toBe(true)
      expect(view.current().notice).toBeNull()

      const passed: AdminPlatformStorageProbe = {
        ok: true,
        reason: '',
        message: '',
        digest: 'sha256:probe-digest',
        bytes: 1024,
        testedAt: '2026-12-26T08:10:00Z',
      }
      await view.resolveTest(passed)

      expect(view.current().probing).toBe(false)
      expect(view.current().probe).toBe(passed)
      expect(view.current().notice).toEqual({
        tone: 'info',
        messageKey: 'admin.platformStorage.notice.probeSuccess',
        params: { digest: 'sha256:probe-digest', bytes: 1024 },
      })
    } finally {
      await view.cleanup()
    }
  })

  test('自检失败如实展示失败 Notice 与后端原因，不伪造通过', async () => {
    const view = await mountStrict()
    try {
      await view.resolveGets(CONFIG)
      await view.act(() => view.current().test())
      const failed: AdminPlatformStorageProbe = {
        ok: false,
        reason: 'write_failed',
        message: 'storage.access_denied',
        digest: '',
        bytes: 0,
        testedAt: '2026-12-26T08:11:00Z',
      }
      await view.resolveTest(failed)

      expect(view.current().probing).toBe(false)
      expect(view.current().probe).toBe(failed)
      expect(view.current().notice).toEqual({
        tone: 'danger',
        messageKey: 'admin.platformStorage.notice.probeFailed',
        detail: 'storage.access_denied',
      })
    } finally {
      await view.cleanup()
    }
  })

  test('保存冲突如实展示冲突 Notice 与后端原因，不重读也不伪造成功', async () => {
    const view = await mountStrict()
    try {
      await view.resolveGets(CONFIG)
      await view.act(() => view.current().patch('bucket', 'bashart-media-next'))
      await view.act(() => view.current().save())
      expect(view.current().saving).toBe(true)

      await view.resolveSave({
        ok: false,
        kind: 'conflict',
        message: 'platform_storage.revision_conflict',
      })

      expect(view.current().saving).toBe(false)
      expect(view.current().notice).toEqual({
        tone: 'warning',
        messageKey: 'admin.platformStorage.notice.conflict',
        detail: 'platform_storage.revision_conflict',
      })
      // 冲突不触发重读；草稿与基线保持不变。
      expect(view.state.getCalls).toBe(2)
      expect(view.state.pendingGets).toHaveLength(0)
      expect(view.current().config).toBe(CONFIG)
      expect(view.current().draft.bucket).toBe('bashart-media-next')
      expect(view.current().dirty).toBe(true)
    } finally {
      await view.cleanup()
    }
  })

  test('读轴未接通（null）落 unavailable 不造空配置基线；reload 后异步结果仍可落地', async () => {
    const view = await mountStrict()
    try {
      expect(view.state.pendingGets).toHaveLength(2)
      await view.resolveGets(null)

      expect(view.current().status).toBe('unavailable')
      expect(view.current().config).toBeNull()
      expect(view.current().draft.bucket).toBe('')
      expect(view.current().dirty).toBe(false)
      expect(view.current().notice).toBeNull()

      await view.act(() => view.current().reload())
      expect(view.state.pendingGets).toHaveLength(1)
      await view.resolveGets(CONFIG)
      expect(view.current().status).toBe('ready')
      expect(view.current().config).toBe(CONFIG)
      expect(view.current().draft).toEqual(DRAFT)
    } finally {
      await view.cleanup()
    }
  })
})
