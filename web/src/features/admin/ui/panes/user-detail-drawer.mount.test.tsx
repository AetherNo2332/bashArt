import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type { AdminStorageOverviewView, AdminUserDetailView } from '../../model/types'
import { BYTES_PER_GB } from '../../model/grant-form'

/**
 * 用户详情抽屉挂载回归：
 * - 概览页签展示用户基础信息与联邦绑定，不展示「尚未接通」警告；
 * - 用户存储页签直接挂载 UserStoragePanel 并支持真实查询，不提示存储未接通；
 * - 未接通的账本 / 任务页签如实展示 admin.users.detail.subpanelsPending；
 * - 切换用户 ID 时重置回概览页签并隔离存储面板状态。
 */

const win = new Window({ url: 'http://localhost:5274/admin/users' })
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
  unobserve() {}
  disconnect() {}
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
let createUnavailableAdminPorts: typeof import('../../api/unavailable-ports')['createUnavailableAdminPorts']
let UserDetailDrawer: typeof import('./user-detail-drawer')['UserDetailDrawer']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ UserDetailDrawer } = await import('./user-detail-drawer'))
})

const USER_DETAIL: AdminUserDetailView = {
  userId: 'u-1',
  provider: 'linuxdo',
  username: 'alice',
  displayName: 'Alice',
  email: 'alice@example.com',
  phone: '13800138000',
  role: 'member',
  status: 'active',
  userGroup: 'vip',
  isPromoter: true,
  emailVerified: true,
  createdAt: '2026-12-01T00:00:00Z',
  lastLoginAt: '2026-12-20T00:00:00Z',
  identities: [
    {
      provider: 'linuxdo',
      subject: 'ld-42',
      providerUsername: 'alice-ld',
      avatarUrl: '',
    },
  ],
}

const STORAGE_OVERVIEW: AdminStorageOverviewView = {
  userId: 'u-1',
  usedBytes: 2 * BYTES_PER_GB,
  reservedBytes: 0,
  effectiveBytes: 12 * BYTES_PER_GB,
  baseBytes: 2 * BYTES_PER_GB,
  grants: [],
}

async function loadMessages() {
  return (await import('../../messages/zh-CN')).default
}

async function mount(options: {
  userId?: string | null
  getUserDetail?: (userId: string) => Promise<AdminUserDetailView | null>
  getUserStorageOverview?: (userId: string) => Promise<AdminStorageOverviewView | null>
} = {}) {
  const device = createFakeDevicePorts()
  const detailCalls: string[] = []
  const storageCalls: string[] = []
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    getUserDetail: async (userId: string) => {
      detailCalls.push(userId)
      if (options.getUserDetail !== undefined) return options.getUserDetail(userId)
      return { ...USER_DETAIL, userId, username: `user-${userId}` }
    },
    getUserStorageOverview: async (userId: string) => {
      storageCalls.push(userId)
      if (options.getUserStorageOverview !== undefined) return options.getUserStorageOverview(userId)
      return { ...STORAGE_OVERVIEW, userId }
    },
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)

  const renderWithUser = async (userId: string | null) => {
    const element: ReactElement = _createElement(UserDetailDrawer, {
      userId,
      onClose: () => undefined,
      ports,
    })
    await _act(async () => {
      root.render(_createElement(DeviceProvider, { ports: device }, element))
    })
    await _act(async () => undefined)
  }

  await renderWithUser(options.userId === undefined ? 'u-1' : options.userId)

  const click = async (target: unknown) => {
    await _act(async () => {
      ;(target as HTMLElement).dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
  }
  const setInputValue = async (input: HTMLInputElement, value: string) => {
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
    await _act(async () => {
      setter.call(input, value)
      input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }
  const tabButton = (label: string) => {
    const dialog = win.document.querySelector('[role="dialog"]')
    if (dialog === null) return undefined
    return Array.from(dialog.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === label,
    ) as HTMLButtonElement | undefined
  }
  const inputByAria = (aria: string) =>
    win.document.querySelector(`input[aria-label="${aria}"]`) as HTMLInputElement | null
  const buttonByText = (text: string) =>
    Array.from(win.document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === text,
    ) as HTMLButtonElement | undefined

  return {
    detailCalls,
    storageCalls,
    renderWithUser,
    click,
    setInputValue,
    tabButton,
    inputByAria,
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

describe('UserDetailDrawer 分页签渲染', () => {
  test('userId 为 null 时不渲染抽屉', async () => {
    const view = await mount({ userId: null })
    try {
      expect(view.dialog()).toBeNull()
      expect(view.detailCalls).toHaveLength(0)
    } finally {
      await view.cleanup()
    }
  })

  test('默认概览页签展示用户基础信息与联邦绑定，且不展示未接通警告', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      expect(view.detailCalls).toEqual(['u-1'])
      const text = view.dialog()?.textContent ?? ''
      expect(text).toContain('user-u-1')
      expect(text).toContain('alice@example.com')
      expect(text).toContain('linuxdo')
      expect(text).toContain('ld-42')
      expect(text).toContain('alice-ld')
      expect(text).not.toContain(zh['admin.users.detail.subpanelsPending'])
    } finally {
      await view.cleanup()
    }
  })

  test('详情加载失败时展示错误提示', async () => {
    const zh = await loadMessages()
    const view = await mount({
      getUserDetail: async () => {
        throw new Error('boom')
      },
    })
    try {
      expect(view.dialog()?.textContent).toContain(zh['admin.users.detail.loadFailed'])
    } finally {
      await view.cleanup()
    }
  })

  test('切换到存储页签后挂载 UserStoragePanel 并自动加载当前用户存储概览', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const storageTab = view.tabButton(zh['admin.users.detail.tab.storage'])
      expect(storageTab).toBeDefined()
      await view.click(storageTab)
      await _act(async () => undefined)

      expect(view.storageCalls).toEqual(['u-1'])
      const afterText = view.dialog()?.textContent ?? ''
      expect(afterText).toContain('u-1')
      expect(afterText).not.toContain(zh['admin.users.detail.subpanelsPending'])
      expect(afterText).toContain(zh['admin.userStorage.stats.used'])
      expect(afterText).toContain(zh['admin.userStorage.stats.effective'])
      expect(afterText).toContain('12.0 GB')

      // 切换用户 ID 后回到概览页签，不保留上一用户的存储状态。
      await view.renderWithUser('u-2')
      expect(view.detailCalls).toEqual(['u-1', 'u-2'])
      expect(view.dialog()?.textContent).toContain('user-u-2')
      expect(view.tabButton(zh['admin.users.detail.tab.overview'])?.getAttribute('aria-selected')).toBe('true')
    } finally {
      await view.cleanup()
    }
  })

  test('账本 / 任务 / 审计页签挂载各自子面板', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      await view.click(view.tabButton(zh['admin.users.detail.tab.creditLedger'])!)
      expect(view.dialog()?.textContent).toContain(zh['admin.users.credit.ledgerTitle'])

      await view.click(view.tabButton(zh['admin.users.detail.tab.tasks'])!)
      expect(view.dialog()?.textContent).toContain(zh['admin.users.tasks.title'])

      await view.click(view.tabButton(zh['admin.users.detail.tab.audit'])!)
      expect(view.dialog()?.textContent).toContain(zh['admin.users.audit.title'])
    } finally {
      await view.cleanup()
    }
  })
})
