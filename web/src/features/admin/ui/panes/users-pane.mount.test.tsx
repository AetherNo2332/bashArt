import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type {
  AdminCurrentActor,
  AdminPromoterView,
  AdminRow,
  AdminStorageOverviewView,
  AdminUserCreditAccountView,
  AdminUserDetailView,
  AdminUserQuery,
  AffiliateSettingsView,
} from '../../model/types'

/**
 * 用户目录面板挂载回归：
 * - 编辑态按行投影带出真实 isPromoter，提交保留推广员（A2）；
 * - role / status / group 筛选与分页传入真实 listUsers query（B1）；
 * - 批量停用抛错时展示分类化失败并保留选中 / 确认弹窗（A11）；
 * - 积分账户列、列设置、启用、加载失败重试、两步调额与详情抽屉 Tab 导航。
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
let t: typeof import('@/i18n')['t']
let configById: typeof import('../../model/route')['configById']
let DEFAULT_USER_COLUMNS: typeof import('../user-detail/user-column-settings')['DEFAULT_USER_COLUMNS']
let readUserColumnSettings: typeof import('../user-detail/user-column-settings')['readUserColumnSettings']
let writeUserColumnSettings: typeof import('../user-detail/user-column-settings')['writeUserColumnSettings']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ UsersPane } = await import('./users-pane'))
  ;({ configById } = await import('../../model/route'))
  ;({ t } = await import('@/i18n'))
  ;({ DEFAULT_USER_COLUMNS, readUserColumnSettings, writeUserColumnSettings } = await import(
    '../user-detail/user-column-settings'
  ))
})

const ZH = {
  edit: '编辑',
  save: '保存',
  new: '新增',
  bulkDisable: '批量禁用',
  next: '下一页',
  prev: '上一页',
  loadFailed: '用户列表加载失败',
  retry: '重试',
  columns: '列设置',
  enable: '启用',
  adjustCredit: '调额两步核对',
  toReview: '下一步：核对',
  back: '返回修改',
  confirm: '确认调额',
  done: '完成',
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
  listUsers?: (query?: AdminUserQuery) => Promise<{ rows: AdminRow[]; total: number; page: number }>
  listUserGroups?: () => Promise<{ rows: AdminRow[]; total: number; page: number }>
  createUser?: AdminPorts['createUser']
  updateUser?: AdminPorts['updateUser']
  bulkDisableUsers?: AdminPorts['bulkDisableUsers']
  getUserDetail?: AdminPorts['getUserDetail']
  getAdminPromoter?: AdminPorts['getAdminPromoter']
  getAffiliateSettings?: AdminPorts['getAffiliateSettings']
  getUserCreditAccounts?: AdminPorts['getUserCreditAccounts']
  getUserStorageOverview?: AdminPorts['getUserStorageOverview']
  grantCredits?: AdminPorts['grantCredits']
  currentActor?: AdminCurrentActor
} = {}) {
  writeUserColumnSettings(new Set(DEFAULT_USER_COLUMNS))
  const queries: Array<AdminUserQuery | undefined> = []
  const createCalls: unknown[] = []
  const updateCalls: Array<{ userId: string; req: unknown }> = []
  const bulkCalls: string[][] = []
  const creditAccountCalls: string[][] = []
  const storageOverviewCalls: string[] = []
  const grantCalls: Array<{ userId: string; amountMicrocredits: number; memo?: string }> = []

  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    listUserGroups: async () => {
      if (options.listUserGroups !== undefined) return options.listUserGroups()
      return { rows: [], total: 0, page: 1 }
    },
    createUser: async (req) => {
      createCalls.push(req)
      if (options.createUser !== undefined) return options.createUser(req)
      return { ok: true }
    },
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
    getUserDetail: options.getUserDetail ?? (async () => null),
    getAdminPromoter: options.getAdminPromoter ?? (async () => null),
    getAffiliateSettings: options.getAffiliateSettings ?? (async () => null),
    getUserCreditAccounts: async (userIds) => {
      creditAccountCalls.push([...userIds])
      if (options.getUserCreditAccounts !== undefined) return options.getUserCreditAccounts(userIds)
      return []
    },
    getUserStorageOverview: async (userId) => {
      storageOverviewCalls.push(userId)
      if (options.getUserStorageOverview !== undefined) return options.getUserStorageOverview(userId)
      return null
    },
    grantCredits: async (userId, amountMicrocredits, memo) => {
      grantCalls.push({ userId, amountMicrocredits, memo })
      if (options.grantCredits !== undefined) return options.grantCredits(userId, amountMicrocredits, memo)
      return { ok: true, key: userId, revision: null }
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
    currentActor: options.currentActor,
  })
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => undefined)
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
  const triggerByLabel = (label: string) =>
    Array.from(dialog()?.querySelectorAll('label') ?? [])
      .find((el) => el.textContent?.includes(label))
      ?.querySelector('button') as HTMLButtonElement | null
  const optionByText = (text: string) =>
    Array.from(win.document.querySelectorAll('[role="option"]')).find(
      (el) => el.textContent?.trim() === text,
    ) as HTMLElement | undefined

  return {
    queries,
    createCalls,
    updateCalls,
    bulkCalls,
    creditAccountCalls,
    storageOverviewCalls,
    grantCalls,
    click,
    setInputValue,
    buttonByText,
    dialog,
    rows,
    triggerByLabel,
    optionByText,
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
      listUserGroups: async () => ({
        rows: [{ id: 'g-vip', code: 'vip', name: 'VIP' }],
        total: 1,
        page: 1,
      }),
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

      const groupTrigger = win.document.querySelector(
        'button[aria-label="按用户组筛选"]',
      ) as unknown as HTMLButtonElement
      await view.click(groupTrigger)
      const groupOption = Array.from(win.document.querySelectorAll('[role="option"]')).find(
        (el) => el.textContent?.trim() === 'VIP',
      )
      expect(groupOption).toBeDefined()
      await view.click(groupOption!)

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

  test('加载失败清空列表并展示失败提示与重试按钮，重试后重新读取', async () => {
    let calls = 0
    const view = await mount({
      listUsers: async () => {
        calls += 1
        if (calls === 1) throw new Error('network down')
        return { rows: [userRow(1)], total: 1, page: 1 }
      },
    })
    try {
      expect(win.document.body.textContent).toContain(ZH.loadFailed)
      expect(view.rows()).toHaveLength(0)
      expect(win.document.body.textContent).toContain('第 1 / 1 页，共 0 条')
      const retry = view.buttonByText(ZH.retry)
      expect(retry).toBeDefined()
      await view.click(retry)
      await _act(async () => undefined)
      await _act(async () => undefined)
      expect(view.queries).toHaveLength(2)
      expect(view.rows()).toHaveLength(1)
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

describe('UsersPane：角色 user 选项与推广人三态筛选', () => {
  test('role 筛选含 user；推广人三态映射 promoter:true/false/undefined 且重置分页', async () => {
    const view = await mount({
      listUsers: async (query) => ({
        rows: [userRow(1, { isPromoter: true }), userRow(2, { isPromoter: false })],
        total: 2,
        page: query?.page ?? 1,
      }),
    })
    try {
      const roleGroup = win.document.querySelector('[role="group"][aria-label="按角色筛选"]')!
      const roleButtons = Array.from(roleGroup.querySelectorAll('button'))
      expect(roleButtons.some((button) => button.textContent?.trim() === t('admin.filter.role.user'))).toBe(true)
      await view.click(roleButtons.find((button) => button.textContent?.trim() === t('admin.filter.role.user')))
      expect(view.queries.at(-1)).toMatchObject({ role: 'user', promoter: undefined, page: 1 })

      const promoterGroup = win.document.querySelector('[role="group"][aria-label="按推广人筛选"]')!
      const promoterButtons = Array.from(promoterGroup.querySelectorAll('button'))
      const promoterLabels = promoterButtons.map((button) => button.textContent?.trim())
      expect(promoterLabels).toContain(t('admin.users.filter.promoter.yes'))
      expect(promoterLabels).toContain(t('admin.users.filter.promoter.no'))

      await view.click(promoterButtons.find((button) => button.textContent?.trim() === t('admin.users.filter.promoter.yes')))
      expect(view.queries.at(-1)).toMatchObject({ role: 'user', promoter: true, page: 1 })

      await view.click(promoterButtons.find((button) => button.textContent?.trim() === t('admin.users.filter.promoter.no')))
      expect(view.queries.at(-1)).toMatchObject({ role: 'user', promoter: false, page: 1 })

      await view.click(promoterButtons.find((button) => button.textContent?.trim() === t('admin.filter.all')))
      expect(view.queries.at(-1)).toMatchObject({ promoter: undefined, page: 1 })
    } finally {
      await view.cleanup()
    }
  })

  test('列表按行投影 isPromoter 展示推广人标记，非推广人留空', async () => {
    const view = await mount({
      listUsers: async () => ({
        rows: [userRow(1, { isPromoter: true }), userRow(2, { isPromoter: false })],
        total: 2,
        page: 1,
      }),
    })
    try {
      const promoterCell = (index: number) =>
        view.rows()[index]!.querySelectorAll('td')[3]?.textContent?.trim()
      expect(promoterCell(0)).toBe(t('admin.users.promoterBadge'))
      expect(promoterCell(1)).toBe('—')
    } finally {
      await view.cleanup()
    }
  })
})

describe('UsersPane：积分列与列设置', () => {
  test('当前页加载后调一次 getUserCreditAccounts，按 userId 展示可用/冻结积分，缺失为 —', async () => {
    const account: AdminUserCreditAccountView = {
      userId: 'u1',
      availableMicrocredits: 12345,
      reservedMicrocredits: 678,
    }
    const view = await mount({
      listUsers: async () => ({
        rows: [userRow(1), userRow(2), userRow(3, { status: 'disabled' })],
        total: 3,
        page: 1,
      }),
      getUserCreditAccounts: async () => [account],
    })
    try {
      expect(view.creditAccountCalls).toEqual([['u1', 'u2', 'u3']])
      const headers = Array.from(win.document.querySelectorAll('table thead th')).map((th) => th.textContent?.trim())
      expect(headers).toContain(t('admin.column.availableCredits'))
      expect(headers).toContain(t('admin.column.reservedCredits'))
      expect(headers).toContain(t('admin.column.promoter'))

      const firstCells = Array.from(view.rows()[0]!.querySelectorAll('td')).map((td) => td.textContent?.trim())
      expect(firstCells).toContain('12345')
      expect(firstCells).toContain('678')
      const secondCells = Array.from(view.rows()[1]!.querySelectorAll('td')).map((td) => td.textContent?.trim())
      expect(secondCells.filter((cell) => cell === '—').length).toBeGreaterThanOrEqual(3)
    } finally {
      await view.cleanup()
    }
  })

  test('列设置弹层切换列可见性并持久化，恢复默认重新展示', async () => {
    const view = await mount()
    try {
      expect(win.document.body.textContent).toContain(t('admin.column.availableCredits'))
      await view.click(view.buttonByText(ZH.columns))
      const columnsCheckbox = win.document.querySelector(
        `input[aria-label="${t('admin.column.availableCredits')}"]`,
      ) as unknown as HTMLInputElement
      expect(columnsCheckbox).not.toBeNull()
      expect(columnsCheckbox.checked).toBe(true)
      const headers = () =>
        Array.from(win.document.querySelectorAll('table thead th')).map((th) => th.textContent?.trim())
      expect(headers()).toContain(t('admin.column.availableCredits'))
      await view.click(columnsCheckbox)
      await _act(async () => undefined)
      expect(headers()).not.toContain(t('admin.column.availableCredits'))
      expect([...readUserColumnSettings()]).not.toContain('availableMicrocredits')

      const reset = view.buttonByText(t('admin.users.columns.reset'))
      await view.click(reset)
      await _act(async () => undefined)
      expect(headers()).toContain(t('admin.column.availableCredits'))
    } finally {
      await view.cleanup()
    }
  })
})

describe('UsersPane：启用停用行与两步调额', () => {
  test('已停用行禁用 checkbox 且提供启用动作，提交 status=active 并刷新', async () => {
    const view = await mount({
      listUsers: async () => ({ rows: [userRow(1, { status: 'disabled' })], total: 1, page: 1 }),
    })
    try {
      const checkbox = win.document.querySelector('input[aria-label="选择 User 1"]') as unknown as HTMLInputElement
      expect(checkbox.disabled).toBe(true)
      const enable = view.buttonByText(ZH.enable, view.rows()[0]!)
      expect(enable).toBeDefined()
      await view.click(enable)
      await _act(async () => undefined)
      await _act(async () => undefined)
      expect(view.updateCalls).toHaveLength(1)
      expect(view.updateCalls[0]).toEqual({
        userId: 'u1',
        req: expect.objectContaining({ status: 'active', displayName: 'User 1', role: 'member' }),
      })
      expect(win.document.body.textContent).toContain(t('admin.users.enableSuccess'))
    } finally {
      await view.cleanup()
    }
  })

  test('调额禁止 0 / 非整数；两步核对展示目标与备注，可返回修改，确认提交 grantCredits', async () => {
    const view = await mount({
      listUsers: async () => ({ rows: [userRow(1, { name: 'Alice' })], total: 1, page: 1 }),
      grantCredits: async () => ({ ok: true, key: 'u1', revision: null }),
    })
    try {
      await view.click(view.buttonByText(t('admin.action.adjustCredit'), view.rows()[0]!))
      const dialog = view.dialog()!
      expect(dialog.textContent).toContain(t('admin.users.creditAdjust.step1'))

      const amountInput = dialog.querySelector('#credit-adjust-amount') as unknown as HTMLInputElement
      const memoInput = dialog.querySelector('#credit-adjust-memo') as unknown as HTMLInputElement
      await view.setInputValue(amountInput, '0')
      await view.click(view.buttonByText(ZH.toReview, dialog)!)
      expect(dialog.textContent).toContain(t('admin.users.creditAdjust.error.invalidAmount'))
      expect(view.grantCalls).toHaveLength(0)

      await view.setInputValue(amountInput, '12.5')
      await view.click(view.buttonByText(ZH.toReview, dialog)!)
      expect(dialog.textContent).toContain(t('admin.users.creditAdjust.error.invalidAmount'))

      await view.setInputValue(amountInput, '10000')
      await view.setInputValue(memoInput, '补偿')
      await view.click(view.buttonByText(ZH.toReview, dialog)!)
      const review = view.dialog()!
      expect(review.textContent).toContain(t('admin.users.creditAdjust.step2'))
      expect(review.textContent).toContain('Alice')
      expect(review.textContent).toContain('10000')
      expect(review.textContent).toContain('补偿')

      await view.click(view.buttonByText(ZH.back, review)!)
      const backToInput = view.dialog()!
      expect(backToInput.textContent).toContain(t('admin.users.creditAdjust.step1'))
      await view.click(view.buttonByText(ZH.toReview, backToInput)!)
      await view.click(view.buttonByText(ZH.confirm, view.dialog()!)!)
      await _act(async () => undefined)

      expect(view.grantCalls).toEqual([{ userId: 'u1', amountMicrocredits: 10000, memo: '补偿' }])
      expect(view.dialog()?.textContent).toContain(t('admin.users.creditAdjust.success'))
    } finally {
      await view.cleanup()
    }
  })

  test('调额失败展示分类化后端 message', async () => {
    const view = await mount({
      grantCredits: async () => ({ ok: false, kind: 'forbidden', message: 'admin credit grant denied' }),
    })
    try {
      await view.click(view.buttonByText(t('admin.action.adjustCredit'), view.rows()[0]!))
      const dialog = view.dialog()!
      await view.setInputValue(dialog.querySelector('#credit-adjust-amount') as unknown as HTMLInputElement, '-500')
      await view.click(view.buttonByText(ZH.toReview, dialog)!)
      await view.click(view.buttonByText(ZH.confirm, view.dialog()!)!)
      await _act(async () => undefined)
      expect(view.grantCalls).toEqual([{ userId: 'u1', amountMicrocredits: -500, memo: undefined }])
      expect(view.dialog()?.textContent).toContain('调额失败（forbidden）：admin credit grant denied')
    } finally {
      await view.cleanup()
    }
  })
})

describe('UsersPane：详情抽屉推广人区与 Tab 导航', () => {
  test('详情抽屉按 Tab 展示推广人数据与积分流水不可用空态', async () => {
    const detail: AdminUserDetailView = {
      userId: 'u1',
      username: 'alice',
      email: 'a@example.com',
      displayName: 'Alice',
      role: 'user',
      status: 'active',
      userGroup: 'vip',
      isPromoter: true,
      emailVerified: true,
      phone: '',
      createdAt: '2026-12-01T00:00:00Z',
      lastLoginAt: '2026-12-20T00:00:00Z',
      provider: '',
      identities: [],
    }
    const promoter: AdminPromoterView = {
      code: 'ALICE-PROMO',
      rateBps: 1500,
      enabled: true,
      mode: 'assigned',
      referredCount: 4,
      paidInviteeCount: 2,
      commissionCount: 1,
      totalCommissionMicrocredits: 9000,
      rechargeAmountCents: 0,
    }
    const settings: AffiliateSettingsView = { enabled: true, mode: 'assigned', rateBps: 1500 }
    const view = await mount({
      getAdminPromoter: async () => promoter,
      getAffiliateSettings: async () => settings,
      getUserDetail: async () => detail,
    })
    try {
      await view.click(view.buttonByText('详情', view.rows()[0]!))
      await _act(async () => undefined)
      const dialog = view.dialog()!
      expect(dialog.textContent).toContain(t('admin.users.detail.tab.overview'))
      expect(dialog.textContent).toContain(t('admin.users.detail.noIdentities'))
      expect(dialog.textContent).toContain(t('admin.users.detail.tab.promoter'))

      await view.click(view.buttonByText(t('admin.users.detail.tab.promoter'), dialog)!)
      await _act(async () => undefined)
      expect(dialog.textContent).toContain('ALICE-PROMO')
      expect(dialog.textContent).toContain('15%')
      expect(dialog.textContent).toContain(t('admin.promoter.hint.assigned'))

      await view.click(view.buttonByText(t('admin.users.detail.tab.creditLedger'), dialog)!)
      await _act(async () => undefined)
      await _act(async () => undefined)
      expect(dialog.textContent).toContain(t('admin.users.credit.unavailable'))

      await view.click(view.buttonByText(t('admin.users.detail.tab.adminActions'), dialog)!)
      await _act(async () => undefined)
      expect(dialog.textContent).toContain(t('admin.action.adjustCredit'))
    } finally {
      await view.cleanup()
    }
  })

  test('存储页签按抽屉用户自动取数，不渲染目标用户输入框', async () => {
    const detail: AdminUserDetailView = {
      userId: 'u1',
      username: 'alice',
      email: 'a@example.com',
      displayName: 'Alice',
      role: 'user',
      status: 'active',
      userGroup: 'vip',
      isPromoter: false,
      emailVerified: true,
      phone: '',
      createdAt: '2026-12-01T00:00:00Z',
      lastLoginAt: '2026-12-20T00:00:00Z',
      provider: '',
      identities: [],
    }
    const overview: AdminStorageOverviewView = {
      userId: 'u1',
      usedBytes: 0,
      reservedBytes: 0,
      effectiveBytes: 0,
      baseBytes: 0,
      grants: [],
    }
    const view = await mount({
      getUserDetail: async () => detail,
      getUserStorageOverview: async () => overview,
    })
    try {
      await view.click(view.buttonByText('详情', view.rows()[0]!))
      await _act(async () => undefined)
      const dialog = view.dialog()!
      expect(dialog.textContent).toContain(t('admin.users.detail.tab.storage'))

      await view.click(view.buttonByText(t('admin.users.detail.tab.storage'), dialog)!)
      await _act(async () => undefined)
      await _act(async () => undefined)

      expect(view.storageOverviewCalls).toEqual(['u1'])
      const targetInput = dialog.querySelector(
        `input[aria-label="${t('admin.userStorage.targetUser.label')}"]`,
      )
      expect(targetInput).toBeNull()
      expect(dialog.textContent).toContain(t('admin.userStorage.stats.used'))
    } finally {
      await view.cleanup()
    }
  })
})

describe('UsersPane：身份来源列、新建状态与自我编辑限制（U2 / U5 / U6）', () => {
  test('身份来源列按行投影展示 provider，列设置白名单包含该列', async () => {
    const view = await mount({
      listUsers: async () => ({
        rows: [userRow(1, { provider: 'linuxdo' })],
        total: 1,
        page: 1,
      }),
    })
    try {
      expect(view.rows()[0]!.textContent).toContain('linuxdo')
      await view.click(view.buttonByText(ZH.columns))
      expect(
        win.document.querySelectorAll('input[type="checkbox"][aria-label]').length,
      ).toBeGreaterThanOrEqual(10)
    } finally {
      await view.cleanup()
    }
  })

  test('新建表单状态 Select 提交 status=disabled；分组选项来自 listUserGroups', async () => {
    const view = await mount({
      listUserGroups: async () => ({
        rows: [{ id: 'g-vip', code: 'vip', name: 'VIP' }],
        total: 1,
        page: 1,
      }),
    })
    try {
      await view.click(view.buttonByText(ZH.new))
      const dialog = view.dialog()!
      const inputs = dialog.querySelectorAll('input')
      await view.setInputValue(inputs[0] as HTMLInputElement, 'alice')
      await view.setInputValue(inputs[1] as HTMLInputElement, 'a@example.com')
      await view.setInputValue(inputs[3] as HTMLInputElement, 'secret')

      const statusTrigger = view.triggerByLabel(t('admin.users.field.status'))!
      await view.click(statusTrigger)
      await view.click(view.optionByText('disabled')!)
      await _act(async () => undefined)

      await view.click(view.buttonByText(ZH.save, dialog)!)
      await _act(async () => undefined)

      expect(view.createCalls).toHaveLength(1)
      expect(view.createCalls[0]).toEqual(
        expect.objectContaining({ status: 'disabled' }),
      )
    } finally {
      await view.cleanup()
    }
  })

  test('自我编辑：停用选项与非管理员角色选项锁定，不允许自我停用 / 自我降级', async () => {
    const view = await mount({
      currentActor: { userId: 'u1', role: 'admin' },
      listUsers: async () => ({
        rows: [userRow(1, { role: 'admin' })],
        total: 1,
        page: 1,
      }),
    })
    try {
      await view.click(view.buttonByText(ZH.edit, view.rows()[0]!))
      const dialog = view.dialog()!
      expect(dialog).not.toBeNull()

      await view.click(view.triggerByLabel(t('admin.users.field.status'))!)
      const disabledStatus = view.optionByText('disabled')
      expect(disabledStatus?.getAttribute('aria-disabled')).toBe('true')

      await view.click(view.triggerByLabel(t('admin.users.field.role'))!)
      const lockedUser = view.optionByText('普通用户')
      const lockedMember = view.optionByText('普通成员')
      const adminOption = view.optionByText('管理员')
      expect(lockedUser?.getAttribute('aria-disabled')).toBe('true')
      expect(lockedMember?.getAttribute('aria-disabled')).toBe('true')
      expect(adminOption?.getAttribute('aria-disabled')).not.toBe('true')
    } finally {
      await view.cleanup()
    }
  })

  test('批量停用跳过项进入回执：skipped 计数展示', async () => {
    const view = await mount({
      bulkDisableUsers: async () => ({ disabled: ['u1'], skipped: ['u2'] }),
    })
    try {
      await view.click(win.document.querySelector('input[aria-label="选择 User 1"]'))
      await view.click(view.buttonByText(ZH.bulkDisable))
      const dialog = view.dialog()!
      const confirmButtons = Array.from(dialog.querySelectorAll('button'))
      await view.click(confirmButtons[confirmButtons.length - 1])
      await _act(async () => undefined)

      expect(win.document.body.textContent).toContain('跳过 1 个')
    } finally {
      await view.cleanup()
    }
  })
})
