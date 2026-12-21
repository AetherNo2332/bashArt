import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type { AdminRow, AdminUserQuery } from '../../model/types'

/**
 * 用户目录面板挂载回归：
 * - 编辑态按行投影带出真实 isPromoter，提交保留推广员（A2）；
 * - role / status / group 筛选与分页传入真实 listUsers query（B1）；
 * - 批量停用抛错时展示分类化失败并保留选中 / 确认弹窗（A11）。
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
let createUnavailableAdminPorts: typeof import('../../api/unavailable-ports')['createUnavailableAdminPorts']
let UsersPane: typeof import('./users-pane')['UsersPane']
let configById: typeof import('../../model/route')['configById']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ UsersPane } = await import('./users-pane'))
  ;({ configById } = await import('../../model/route'))
})

const ZH = {
  edit: '编辑',
  save: '保存',
  bulkDisable: '批量禁用',
  next: '下一页',
  prev: '上一页',
  loadFailed: '用户列表加载失败',
}

function userRow(index: number, overrides: Partial<AdminRow> = {}): AdminRow {
  return {
    id: `u${index}`,
    name: `User ${index}`,
    role: 'member',
    status: 'active',
    group: 'vip',
    email: `u${index}@example.com`,
    time: '2026-12-19T00:00:00Z',
    isPromoter: index === 1,
    ...overrides,
  }
}

async function mount(options: {
  listUsers?: (query?: AdminUserQuery) => Promise<{ rows: AdminRow[]; total: number; page: number } | null>
  updateUser?: AdminPorts['updateUser']
  bulkDisableUsers?: AdminPorts['bulkDisableUsers']
} = {}) {
  const queries: Array<AdminUserQuery | undefined> = []
  const updateCalls: Array<{ userId: string; req: unknown }> = []
  const bulkCalls: string[][] = []
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    listUsers: async (query) => {
      queries.push(query)
      if (options.listUsers !== undefined) return options.listUsers(query)
      return { rows: [userRow(1)], total: 1, page: query?.page ?? 1 }
    },
    updateUser: async (userId, req) => {
      updateCalls.push({ userId, req })
      if (options.updateUser !== undefined) return options.updateUser(userId, req)
      return { ok: true }
    },
    bulkDisableUsers: async (ids) => {
      bulkCalls.push([...ids])
      if (options.bulkDisableUsers !== undefined) return options.bulkDisableUsers(ids)
      return { disabled: [...ids], skipped: [] }
    },
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const config = configById('users')!
  const element: ReactElement = _createElement(UsersPane, {
    config,
    data: { status: 'ready', rows: [], record: null, overview: null, page: 1, total: 0 },
    ports,
  })
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => undefined)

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
  const buttonByText = (
    text: string,
    rootEl: { querySelectorAll(selector: string): ArrayLike<Element> } = win.document,
  ) =>
    Array.from(rootEl.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === text,
    ) as HTMLButtonElement | undefined
  const dialog = () => win.document.querySelector('[role="dialog"]') as HTMLElement | null
  const rows = () =>
    Array.from(win.document.querySelectorAll('table tbody tr')) as unknown as HTMLElement[]

  return {
    queries,
    updateCalls,
    bulkCalls,
    click,
    setInputValue,
    buttonByText,
    dialog,
    rows,
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('UsersPane：编辑保留真实 isPromoter', () => {
  test('行投影 isPromoter=true 时开关为真实初值，保存提交 true 而非 false', async () => {
    const view = await mount({
      listUsers: async () => ({
        rows: [
          userRow(1, { name: 'Alice', isPromoter: true, group: 'vip', role: 'member', status: 'active' }),
        ],
        total: 1,
        page: 1,
      }),
    })
    try {
      const firstRow = view.rows()[0]!
      const edit = view.buttonByText(ZH.edit, firstRow)
      expect(edit).toBeDefined()
      await view.click(edit)

      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      const promoterSwitch = dialog!.querySelector('[role="switch"]')
      expect(promoterSwitch?.getAttribute('data-state')).toBe('checked')

      const save = view.buttonByText(ZH.save, dialog!)
      expect(save).toBeDefined()
      await view.click(save)
      await _act(async () => undefined)

      expect(view.updateCalls).toHaveLength(1)
      expect(view.updateCalls[0]).toEqual({
        userId: 'u1',
        req: expect.objectContaining({
          displayName: 'Alice',
          role: 'member',
          status: 'active',
          userGroup: 'vip',
          isPromoter: true,
        }),
      })
    } finally {
      await view.cleanup()
    }
  })
})

describe('UsersPane：筛选与分页传真实 query', () => {
  test('role / status / group 筛选与下一页都进入 listUsers 查询；总数来自响应', async () => {
    const view = await mount({
      listUsers: async (query) => {
        if (query?.page === 2) {
          return { rows: [userRow(21), userRow(22)], total: 22, page: 2 }
        }
        return {
          rows: Array.from({ length: 20 }, (_, index) => userRow(index + 1)),
          total: 22,
          page: 1,
        }
      },
    })
    try {
      expect(view.queries[0]).toEqual({
        search: undefined,
        role: undefined,
        status: undefined,
        group: undefined,
        page: 1,
        pageSize: 20,
      })
      // 第一页两页总数：下一页可用，上一页禁用。
      const nextButton = () => view.buttonByText(ZH.next)!
      expect(nextButton().disabled).toBe(false)
      expect(view.buttonByText(ZH.prev)?.disabled).toBe(true)

      const roleGroup = win.document.querySelector('[role="group"][aria-label="按角色筛选"]')!
      const roleButtons = Array.from(roleGroup.querySelectorAll('button'))
      await view.click(roleButtons.find((button) => button.textContent?.trim() === '普通成员'))

      const statusGroup = win.document.querySelector('[role="group"][aria-label="按状态筛选"]')!
      const statusButtons = Array.from(statusGroup.querySelectorAll('button'))
      await view.click(statusButtons.find((button) => button.textContent?.trim() === '已停用'))

      const groupInput = win.document.querySelector(
        'input[aria-label="按用户组筛选"]',
      ) as unknown as HTMLInputElement
      await view.setInputValue(groupInput, 'vip')

      expect(view.queries.at(-1)).toEqual({
        search: undefined,
        role: 'member',
        status: 'disabled',
        group: 'vip',
        page: 1,
        pageSize: 20,
      })

      await view.click(nextButton())
      expect(view.queries.at(-1)).toEqual({
        search: undefined,
        role: 'member',
        status: 'disabled',
        group: 'vip',
        page: 2,
        pageSize: 20,
      })
      expect(view.rows()).toHaveLength(2)
      // 第二页：上一页可用、下一页禁用；摘要展示真实总数。
      expect(view.buttonByText(ZH.prev)?.disabled).toBe(false)
      expect(view.buttonByText(ZH.next)?.disabled).toBe(true)
      expect(win.document.body.textContent).toContain('第 2 / 2 页，共 22 条')

      await view.click(view.buttonByText(ZH.prev))
      expect(view.queries.at(-1)).toMatchObject({ page: 1, pageSize: 20, role: 'member', status: 'disabled', group: 'vip' })
    } finally {
      await view.cleanup()
    }
  })

  test('加载失败清空列表并展示失败提示，分页摘要回到 0 条', async () => {
    const view = await mount({
      listUsers: async () => {
        throw new Error('network down')
      },
    })
    try {
      expect(win.document.body.textContent).toContain(ZH.loadFailed)
      expect(view.rows()).toHaveLength(0)
      expect(win.document.body.textContent).toContain('第 1 / 1 页，共 0 条')
    } finally {
      await view.cleanup()
    }
  })
})

describe('UsersPane：批量停用失败提示与状态保留', () => {
  test('端口抛分类错误时展示 kind + message，保留选中项与确认弹窗且不重读列表', async () => {
    const view = await mount({
      bulkDisableUsers: async () => {
        throw { kind: 'forbidden', status: 403, code: 'identity.denied', message: 'admin role required' }
      },
    })
    try {
      const rowCheckbox = win.document.querySelector(
        'input[aria-label="选择 User 1"]',
      ) as unknown as HTMLInputElement
      expect(rowCheckbox).not.toBeNull()
      await view.click(rowCheckbox)

      const bulkButton = view.buttonByText(ZH.bulkDisable)
      expect(bulkButton?.disabled).toBe(false)
      await view.click(bulkButton)

      let dialog = view.dialog()
      expect(dialog).not.toBeNull()
      const confirmButtons = Array.from(dialog!.querySelectorAll('button'))
      await view.click(confirmButtons[confirmButtons.length - 1])
      await _act(async () => undefined)

      expect(view.bulkCalls).toEqual([['u1']])
      expect(win.document.body.textContent).toContain('批量停用失败（forbidden）admin role required')
      // 失败保留选中与确认态：弹窗仍在，批量按钮仍可用，列表未被重读。
      dialog = view.dialog()
      expect(dialog).not.toBeNull()
      expect(view.buttonByText(ZH.bulkDisable)?.disabled).toBe(false)
      expect(win.document.body.textContent).toContain('已选 1 项')
      expect(view.queries).toHaveLength(1)
    } finally {
      await view.cleanup()
    }
  })

  test('批量停用成功清空选择、关闭弹窗并重读列表', async () => {
    const view = await mount({
      bulkDisableUsers: async (ids) => ({ disabled: [...ids], skipped: [] }),
    })
    try {
      await view.click(win.document.querySelector('input[aria-label="选择 User 1"]'))
      await view.click(view.buttonByText(ZH.bulkDisable))
      const dialog = view.dialog()!
      const confirmButtons = Array.from(dialog.querySelectorAll('button'))
      await view.click(confirmButtons[confirmButtons.length - 1])
      await _act(async () => undefined)

      expect(view.dialog()).toBeNull()
      expect(view.queries.length).toBeGreaterThanOrEqual(2)
      expect(win.document.body.textContent).toContain('已停用 1 个，跳过 0 个')
      expect(view.buttonByText(ZH.bulkDisable)?.disabled).toBe(true)
    } finally {
      await view.cleanup()
    }
  })
})
