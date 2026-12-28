import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { FakeDevicePorts } from '@/foundation/device'
import type { AdminPorts, AdminWriteResult } from '../model/ports'
import type {
  AdminStorageGrantDraft,
  AdminStorageOverviewView,
} from '../model/types'
import { BYTES_PER_GB } from '../model/grant-form'

/**
 * 后台「用户存储」面板挂载回归：按用户 ID 拉取概览与账本、发放参数经端口透传、
 * 撤销原因必填 + 二次确认、分类化失败如实展示。不接真实后端；端口以注入 fake 覆盖。
 */

const win = new Window({ url: 'http://localhost:5274/admin/user-storage' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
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
let _createRoot: typeof import('react-dom/client')['createRoot']
let DeviceProvider: typeof import('@/shared/device/device-context')['DeviceProvider']
let createFakeDevicePorts: typeof import('@/foundation/device')['createFakeDevicePorts']
let createUnavailableAdminPorts: typeof import('../api/unavailable-ports')['createUnavailableAdminPorts']
let UserStoragePanel: typeof import('./user-storage-panel')['UserStoragePanel']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ UserStoragePanel } = await import('./user-storage-panel'))
})

const OVERVIEW: AdminStorageOverviewView = {
  userId: 'u1',
  usedBytes: 2 * BYTES_PER_GB,
  reservedBytes: 0,
  effectiveBytes: 12 * BYTES_PER_GB,
  baseBytes: 2 * BYTES_PER_GB,
  overLimit: false,
  overLimitSince: '',
  graceExpired: false,
  readOnly: false,
  purchasedBytes: 10 * BYTES_PER_GB,
  nextExpiresAt: '2026-12-31T00:00:00Z',
  grants: [
    {
      id: 'grant-1',
      userId: 'u1',
      source: 'admin',
      productName: '',
      bytes: 10 * BYTES_PER_GB,
      durationDays: 30,
      startsAt: '2026-12-01T00:00:00Z',
      expiresAt: '2026-12-31T00:00:00Z',
      revokedAt: '',
      revokedBy: '',
      revokeReason: '',
      referenceKey: '',
      note: '扩容',
      createdBy: 'admin',
      createdAt: '2026-12-01T00:00:00Z',
      status: 'active',
    },
  ],
}

interface FakeState {
  overviewCalls: string[]
  issueCalls: Array<[string, AdminStorageGrantDraft]>
  revokeCalls: Array<[string, string, string]>
  issueResult: AdminWriteResult
  overviewShouldReject: boolean
}

async function mount(overrides: Partial<AdminPorts> = {}, fake: Partial<FakeState> = {}) {
  const device = createFakeDevicePorts()
  const state: FakeState = {
    overviewCalls: [],
    issueCalls: [],
    revokeCalls: [],
    issueResult: { ok: true, key: 'grant-1', revision: null },
    overviewShouldReject: false,
    ...fake,
  }
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    getUserStorageOverview: async (userId: string) => {
      state.overviewCalls.push(userId)
      if (state.overviewShouldReject) throw new Error('assets.invalid_input')
      return OVERVIEW
    },
    issueUserStorageGrant: async (userId: string, draft: AdminStorageGrantDraft) => {
      state.issueCalls.push([userId, draft])
      return state.issueResult
    },
    revokeUserStorageGrant: async (userId: string, grantId: string, reason: string) => {
      state.revokeCalls.push([userId, grantId, reason])
      return { ok: true, key: grantId, revision: null }
    },
    ...overrides,
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(UserStoragePanel, { ports })
  await _act(async () => {
    root.render(_createElement(DeviceProvider, { ports: device }, element))
  })

  const click = async (target: unknown) => {
    await _act(async () => {
      ;(target as HTMLElement).dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
  }
  const inputByAria = (aria: string) =>
    win.document.querySelector(`input[aria-label="${aria}"]`) as HTMLInputElement | null
  const textareaByAria = (aria: string) =>
    win.document.querySelector(`textarea[aria-label="${aria}"]`) as HTMLTextAreaElement | null
  const setInputValue = async (input: HTMLInputElement, value: string) => {
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
    await _act(async () => {
      setter.call(input, value)
      input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }
  const setTextareaValue = async (textarea: HTMLTextAreaElement, value: string) => {
    const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
    await _act(async () => {
      setter.call(textarea, value)
      textarea.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }
  const buttonByText = (text: string) =>
    Array.from(win.document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes(text),
    ) as HTMLButtonElement | undefined

  return {
    device,
    state,
    click,
    inputByAria,
    textareaByAria,
    setInputValue,
    setTextareaValue,
    buttonByText,
    dialog: () => win.document.querySelector('[role="dialog"]') as HTMLElement | null,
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

describe('UserStoragePanel 概览渲染', () => {
  test('未查询时只展示空态提示；输入用户 ID 查询后展示用量 / 额度卡片与账本行', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.overview.empty'])

      const target = view.inputByAria(zh['admin.userStorage.targetUser.label'])!
      await view.setInputValue(target, ' u1 ')
      await view.click(view.buttonByText(zh['admin.userStorage.targetUser.query'])!)

      expect(view.state.overviewCalls).toEqual(['u1'])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.stats.used'])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.stats.effective'])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.stats.base'])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.stats.reserved'])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.stats.remaining'])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.stats.purchased'])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.stats.nextExpiresAt'])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.state.ok'])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.source.admin'])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.status.active'])
      expect(win.document.body.textContent).toContain('10.0 GB')
    } finally {
      await view.cleanup()
    }
  })

  test('概览读轴抛错时展示读取失败提示，不渲染假空账本', async () => {
    const zh = await loadMessages()
    const view = await mount({}, { overviewShouldReject: true })
    try {
      const target = view.inputByAria(zh['admin.userStorage.targetUser.label'])!
      await view.setInputValue(target, 'u1')
      await view.click(view.buttonByText(zh['admin.userStorage.targetUser.query'])!)
      await _act(async () => undefined)
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.overview.loadFailed'])
      expect(win.document.body.textContent).not.toContain(zh['admin.common.emptyTitle'])
    } finally {
      await view.cleanup()
    }
  })
})

describe('UserStoragePanel 发放扩容', () => {
  test('表单按 GB 换算字节，天数 / 备注 / 幂等键经端口透传，成功后展示回执', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const target = view.inputByAria(zh['admin.userStorage.targetUser.label'])!
      await view.setInputValue(target, 'u1')
      await view.click(view.buttonByText(zh['admin.userStorage.targetUser.query'])!)

      const gb = view.inputByAria(zh['admin.userStorage.form.gb'])!
      const days = view.inputByAria(zh['admin.userStorage.form.days'])!
      const note = view.inputByAria(zh['admin.userStorage.form.note'])!
      const ref = view.inputByAria(zh['admin.userStorage.form.referenceKey'])!
      await view.setInputValue(gb, '10')
      await view.setInputValue(days, '30')
      await view.setInputValue(note, '测试备注')
      await view.setInputValue(ref, 'rk-1')
      await view.click(view.buttonByText(zh['admin.userStorage.form.submit'])!)
      await _act(async () => undefined)

      expect(view.state.issueCalls).toEqual([
        [
          'u1',
          {
            bytes: 10 * BYTES_PER_GB,
            durationDays: 30,
            note: '测试备注',
            referenceKey: 'rk-1',
          },
        ],
      ])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.grant.done'])
    } finally {
      await view.cleanup()
    }
  })

  test('容量 / 天数非法时前端拦截，不调用发放端口', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const target = view.inputByAria(zh['admin.userStorage.targetUser.label'])!
      await view.setInputValue(target, 'u1')
      await view.click(view.buttonByText(zh['admin.userStorage.targetUser.query'])!)

      const gb = view.inputByAria(zh['admin.userStorage.form.gb'])!
      await view.setInputValue(gb, '0')
      await view.click(view.buttonByText(zh['admin.userStorage.form.submit'])!)
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.form.error.invalidGb'])
      expect(view.state.issueCalls).toHaveLength(0)
    } finally {
      await view.cleanup()
    }
  })

  test('发放返回分类化失败时如实展示失败回执，不伪造成功', async () => {
    const zh = await loadMessages()
    const view = await mount({}, {
      issueResult: { ok: false, kind: 'invalid_input', message: 'bytes must be positive' },
    })
    try {
      const target = view.inputByAria(zh['admin.userStorage.targetUser.label'])!
      await view.setInputValue(target, 'u1')
      await view.click(view.buttonByText(zh['admin.userStorage.targetUser.query'])!)

      const gb = view.inputByAria(zh['admin.userStorage.form.gb'])!
      const days = view.inputByAria(zh['admin.userStorage.form.days'])!
      await view.setInputValue(gb, '10')
      await view.setInputValue(days, '30')
      await view.click(view.buttonByText(zh['admin.userStorage.form.submit'])!)
      await _act(async () => undefined)

      expect(view.state.issueCalls).toHaveLength(1)
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.grant.failed'])
    } finally {
      await view.cleanup()
    }
  })
})

describe('UserStoragePanel 撤销扩容', () => {
  test('原因必填：留空确认不调用撤销端口；填写原因后二次确认携带用户 / 额度 / 原因', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const target = view.inputByAria(zh['admin.userStorage.targetUser.label'])!
      await view.setInputValue(target, 'u1')
      await view.click(view.buttonByText(zh['admin.userStorage.targetUser.query'])!)

      await view.click(view.buttonByText(zh['admin.userStorage.revoke.confirm'])!)
      const dialog = view.dialog()
      expect(dialog).not.toBeNull()

      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      expect(view.state.revokeCalls).toHaveLength(0)
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.revoke.error.reasonRequired'])

      const reason = view.textareaByAria(zh['admin.userStorage.revoke.reasonLabel'])!
      await view.setTextareaValue(reason, '线下退款')
      await view.click(confirm)
      await _act(async () => undefined)

      expect(view.state.revokeCalls).toEqual([['u1', 'grant-1', '线下退款']])
      expect(win.document.body.textContent).toContain(zh['admin.userStorage.revoke.done'])
    } finally {
      await view.cleanup()
    }
  })
})
