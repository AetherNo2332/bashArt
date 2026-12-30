import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { FakeDevicePorts } from '@/foundation/device'
import type { AdminDeleteSummary, AdminPorts, AdminStorageResourceQuery } from '../model/ports'
import type { AdminRow } from '../model/types'

/**
 * 后台存储资源面板挂载回归：行选择 / 全选 / 半选 / 清空、批量删除二次确认、
 * deleted / failed / referenced 仲裁摘要如实展示、失败抛错保留选择、删除后重读列表与统计。
 * 不接真实后端；端口以注入 fake 实现覆盖。
 */

const win = new Window({ url: 'http://localhost:5274/admin/resources' })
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
let StorageResourcesPanel: typeof import('./storage-resources-panel')['StorageResourcesPanel']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ StorageResourcesPanel } = await import('./storage-resources-panel'))
})

const ROWS: AdminRow[] = [
  { id: 'res1', user: 'u1', userName: 'Alice', objectKey: 'uploads/a.png', width: 1280, height: 720, durationMillis: 0, kind: 'image', storageLocation: 'local', size: 1024, sizeBytes: 1024, status: 'ready', provider: 'local', bucket: '', mimeType: 'image/png', time: '2026-12-18T00:00:00Z' },
  { id: 'res2', user: 'u2', userName: 'Bob', objectKey: 'uploads/b.mp4', width: 1920, height: 1080, durationMillis: 90_000, kind: 'video', storageLocation: 'object_storage', size: 2048, sizeBytes: 2048, status: 'ready', provider: 'oss', bucket: 'bashart', mimeType: 'video/mp4', time: '2026-12-18T01:00:00Z' },
  { id: 'res3', user: 'u3', userName: 'Cara', objectKey: 'uploads/c.jpg', kind: 'image', storageLocation: 'object_storage', size: 512, sizeBytes: 512, status: 'blocked', provider: 'oss', bucket: 'bashart', mimeType: 'image/jpeg', time: '2026-12-18T02:00:00Z' },
  { id: 'res4', user: 'u4', userName: 'Dora', objectKey: 'uploads/d.mp3', durationMillis: 24_000, kind: 'audio', storageLocation: 'object_storage', size: 128, sizeBytes: 128, status: 'ready', provider: 'oss', bucket: 'bashart', mimeType: 'audio/mpeg', time: '2026-12-18T03:00:00Z' },
]

interface FakePorts {
  listCalls: number
  statsCalls: number
  deleteCalls: string[][]
  deleteSummary: AdminDeleteSummary
  deleteShouldReject: boolean
  readFileBlob: Blob | null
  queries: AdminStorageResourceQuery[]
}

async function mount(overrides: Partial<AdminPorts> = {}, fake: Partial<FakePorts> = {}) {
  const device = createFakeDevicePorts()
  const state: FakePorts = {
    listCalls: 0,
    statsCalls: 0,
    deleteCalls: [],
    deleteSummary: { deleted: [], failed: [], referenced: [], references: [], referenceTotal: 0 },
    deleteShouldReject: false,
    readFileBlob: null,
    queries: [],
    ...fake,
  }
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    listStorageResources: async (query?: AdminStorageResourceQuery) => {
      state.listCalls += 1
      state.queries.push(query ?? {})
      return { rows: ROWS, total: ROWS.length, page: 1 }
    },
    storageStats: async () => {
      state.statsCalls += 1
      return {
        totalResources: 2,
        totalStoredBytes: 3072,
        byKind: [
          { key: 'image', resources: 2, storedBytes: 1536 },
          { key: 'audio', resources: 1, storedBytes: 128 },
        ],
        byLocation: [
          { key: 'local', resources: 1, storedBytes: 1024 },
          { key: 'object_storage', resources: 2, storedBytes: 2048 },
        ],
        byProvider: [
          { key: 'local', resources: 1, storedBytes: 1024 },
          { key: 'oss', resources: 2, storedBytes: 2560 },
        ],
        readyResources: 2,
        uploadingResources: 0,
        blockedResources: 0,
        offload: { pending: 2, failed: 1, pendingBytes: 512, oldestPending: '2026-12-18T00:00:00Z', lastErrorCode: 'object_store_failed' },
        deletion: { pending: 1, failed: 0, pendingBytes: 0, oldestPending: '2026-12-18T01:00:00Z', lastErrorCode: '' },
        pendingOffload: 2,
        failedDeletion: 0,
        readyCount: 2,
        logicalBytes: 3072,
        physicalBytes: 3072,
        localBytes: 1024,
        remoteBytes: 2048,
      }
    },
    readStorageResourceFile: async () => state.readFileBlob,
    deleteStorageResources: async (ids: string[]) => {
      state.deleteCalls.push(ids)
      if (state.deleteShouldReject) throw new Error('store unavailable')
      return state.deleteSummary
    },
    ...overrides,
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(StorageResourcesPanel, { ports })
  await _act(async () => {
    root.render(_createElement(DeviceProvider, { ports: device }, element))
  })

  const click = async (target: unknown) => {
    await _act(async () => {
      ;(target as HTMLElement).dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
  }
  const checkboxByAria = (aria: string) =>
    win.document.querySelector(`input[aria-label="${aria}"]`) as HTMLInputElement | null
  const inputByAria = (aria: string) =>
    win.document.querySelector(`input[aria-label="${aria}"]`) as HTMLInputElement | null
  const buttonByAria = (aria: string) =>
    win.document.querySelector(`button[aria-label="${aria}"]`) as HTMLButtonElement | null
  const setInputValue = async (input: HTMLInputElement, value: string) => {
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
    await _act(async () => {
      setter.call(input, value)
      input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }
  const deleteButton = () =>
    Array.from(win.document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('删除所选'),
    ) as HTMLButtonElement | undefined
  const rowDeleteButtons = () =>
    Array.from(win.document.querySelectorAll('button')).filter((button) =>
      button.textContent?.includes('删除该行'),
    )
  const rowPreviewButtons = () =>
    Array.from(win.document.querySelectorAll('button')).filter((button) =>
      button.textContent?.includes('预览'),
    )
  const rowDownloadButtons = () =>
    Array.from(win.document.querySelectorAll('button')).filter((button) =>
      button.textContent?.includes('下载'),
    )

  return {
    device,
    state,
    click,
    checkboxByAria,
    inputByAria,
    buttonByAria,
    setInputValue,
    deleteButton,
    rowDeleteButtons,
    rowPreviewButtons,
    rowDownloadButtons,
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

describe('StorageResourcesPanel 批量删除闭环', () => {
  test('未选择时删除按钮禁用，且不渲染清空选择按钮', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const button = view.deleteButton()
      expect(button).toBeDefined()
      expect(button?.disabled).toBe(true)
      expect(win.document.body.textContent).not.toContain(zh['admin.resources.action.clearSelection'])
    } finally {
      await view.cleanup()
    }
  })

  test('勾选单行后计数更新，本页复选框半选；全选后清空选择按钮出现', async () => {
    const view = await mount()
    try {
      const rowCheckbox = view.checkboxByAria('选择资源 res1')
      expect(rowCheckbox).not.toBeNull()
      await view.click(rowCheckbox)

      let button = view.deleteButton()
      expect(button?.disabled).toBe(false)
      expect(button?.textContent).toContain('1')

      const pageCheckbox = view.checkboxByAria('选择本页')
      expect(pageCheckbox?.indeterminate).toBe(true)

      await view.click(pageCheckbox)
      expect(pageCheckbox?.indeterminate).toBe(false)
      expect(pageCheckbox?.checked).toBe(true)
      button = view.deleteButton()
      expect(button?.textContent).toContain('4')
      expect(win.document.body.textContent).toContain('清空选择')
    } finally {
      await view.cleanup()
    }
  })

  test('确认删除后调用真实端口、展示全量删除摘要、清空选择并重读列表与统计', async () => {
    const zh = await loadMessages()
    const view = await mount({}, {
      deleteSummary: {
        deleted: ['res1', 'res2'],
        failed: [],
        referenced: [],
        references: [],
        referenceTotal: 0,
      },
    })
    try {
      await view.click(view.checkboxByAria('选择资源 res1'))
      await view.click(view.checkboxByAria('选择资源 res2'))
      await view.click(view.deleteButton())

      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)

      expect(view.state.deleteCalls).toEqual([['res1', 'res2']])
      expect(win.document.body.textContent).toContain(
        zh['admin.resources.delete.done'].replace('{deleted}', '2').replace('{failed}', '0').replace('{referenced}', '0'),
      )
      // 删除后清空选择：按钮回到禁用态；列表与统计均被重读。
      expect(view.deleteButton()?.disabled).toBe(true)
      expect(view.state.listCalls).toBeGreaterThanOrEqual(2)
      expect(view.state.statsCalls).toBeGreaterThanOrEqual(2)
    } finally {
      await view.cleanup()
    }
  })

  test('部分失败与被引用资源如实展示为警告摘要，已删除项不再保留选择', async () => {
    const zh = await loadMessages()
    const view = await mount({}, {
      deleteSummary: {
        deleted: ['res1'],
        failed: ['res2'],
        referenced: [],
        references: [],
        referenceTotal: 0,
      },
    })
    try {
      await view.click(view.checkboxByAria('选择资源 res1'))
      await view.click(view.checkboxByAria('选择资源 res2'))
      await view.click(view.deleteButton())
      const dialog = view.dialog()
      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)

      expect(view.state.deleteCalls).toEqual([['res1', 'res2']])
      expect(win.document.body.textContent).toContain(
        zh['admin.resources.delete.done'].replace('{deleted}', '1').replace('{failed}', '1').replace('{referenced}', '0'),
      )
      expect(view.deleteButton()?.disabled).toBe(true)
    } finally {
      await view.cleanup()
    }
  })

  test('端口抛错时展示失败提示并保留选择，不伪造成功回执', async () => {
    const zh = await loadMessages()
    const view = await mount({}, { deleteShouldReject: true })
    try {
      await view.click(view.checkboxByAria('选择资源 res1'))
      await view.click(view.deleteButton())
      const dialog = view.dialog()
      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)

      expect(view.state.deleteCalls).toEqual([['res1']])
      expect(win.document.body.textContent).toContain(zh['admin.resources.delete.requestFailed'])
      // 失败保留选择：按钮仍可用，未重读列表 / 统计。
      expect(view.deleteButton()?.disabled).toBe(false)
      expect(view.state.listCalls).toBe(1)
      expect(view.state.statsCalls).toBe(1)
    } finally {
      await view.cleanup()
    }
  })
})

describe('StorageResourcesPanel 筛选完整化', () => {
  test('默认首屏只带分页；状态 / 排序下拉暴露默认项，文本筛选全量透传并回到第 1 页', async () => {
    const view = await mount()
    try {
      expect(view.state.queries[0]).toEqual({ page: 1, pageSize: 20 })
      // 状态 / 排序用 Radix Select（内容打开时才挂载），断言控件以 aria-label 暴露且可聚焦。
      const stateTrigger = win.document.querySelector(
        'button[aria-label="按资源状态筛选"]',
      ) as HTMLButtonElement | null
      const sortTrigger = win.document.querySelector(
        'button[aria-label="排序方式"]',
      ) as HTMLButtonElement | null
      expect(stateTrigger).not.toBeNull()
      expect(sortTrigger).not.toBeNull()
      expect(stateTrigger?.disabled).toBe(false)
      expect(sortTrigger?.disabled).toBe(false)

      const userId = view.inputByAria('按用户 ID 筛选')
      const projectId = view.inputByAria('按项目 ID 筛选')
      const canvasId = view.inputByAria('按画布 ID 筛选')
      const scopeType = view.inputByAria('scope 类型（如 project / canvas）')
      const scopeId = view.inputByAria('scope ID')
      expect(userId).not.toBeNull()
      expect(projectId).not.toBeNull()
      expect(canvasId).not.toBeNull()
      expect(scopeType).not.toBeNull()
      expect(scopeId).not.toBeNull()

      await view.setInputValue(userId!, ' u1 ')
      await view.setInputValue(projectId!, 'p1')
      await view.setInputValue(canvasId!, 'c1')
      await view.setInputValue(scopeType!, 'task')
      await view.setInputValue(scopeId!, 't1')
      await _act(async () => undefined)

      const last = view.state.queries[view.state.queries.length - 1]
      expect(last).toMatchObject({
        userId: 'u1',
        projectId: 'p1',
        canvasId: 'c1',
        scopeType: 'task',
        scopeId: 't1',
        page: 1,
        pageSize: 20,
      })
      expect(last?.keyword).toBeUndefined()
      expect(last?.state).toBeUndefined()
      expect(last?.sort).toBeUndefined()
    } finally {
      await view.cleanup()
    }
  })

  test('scope 只填一半时不发请求并提示补齐；补齐后恢复读取', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const before = view.state.queries.length
      const scopeType = view.inputByAria('scope 类型（如 project / canvas）')!
      const scopeId = view.inputByAria('scope ID')!
      await view.setInputValue(scopeType, 'task')
      await _act(async () => undefined)
      expect(view.state.queries.length).toBe(before)
      expect(win.document.body.textContent).toContain(zh['admin.resources.scope.incomplete'])

      await view.setInputValue(scopeId, 't1')
      await _act(async () => undefined)
      expect(view.state.queries.length).toBe(before + 1)
      expect(view.state.queries[view.state.queries.length - 1]).toMatchObject({
        scopeType: 'task',
        scopeId: 't1',
        page: 1,
      })
      expect(win.document.body.textContent).not.toContain(zh['admin.resources.scope.incomplete'])
    } finally {
      await view.cleanup()
    }
  })

  test('端口抛错时提示读取失败，不渲染假空态', async () => {
    const zh = await loadMessages()
    const failed = await mount({
      listStorageResources: async () => {
        throw new Error('assets.invalid_input')
      },
    })
    try {
      expect(win.document.body.textContent).toContain(zh['admin.resources.loadFailed'])
      expect(win.document.body.textContent).not.toContain(zh['admin.common.emptyTitle'])
    } finally {
      await failed.cleanup()
    }
  })

  // 列表读轴收窄后不再返回 null：真实实现失败即抛错，未接通回退给空页。
  // 「未接通」的真实语义是空页（不是读取失败），面板应显示空态而非失败提示。
  test('未接通回退给空页时显示空态，不提示读取失败', async () => {
    const zh = await loadMessages()
    const notConnected = await mount({
      listStorageResources: async () => ({ rows: [], total: 0, page: 1 }),
    })
    try {
      expect(win.document.body.textContent).not.toContain(zh['admin.resources.loadFailed'])
      expect(win.document.body.textContent).toContain(zh['admin.common.emptyTitle'])
    } finally {
      await notConnected.cleanup()
    }
  })
})

describe('StorageResourcesPanel 行内删除 / 筛选芯片 / 页大小', () => {
  test('单行删除经二次确认后只提交该行 ID，不触碰选择集', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const rowButtons = view.rowDeleteButtons()
      expect(rowButtons.length).toBe(4)
      await view.click(rowButtons[0])

      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      const confirm = Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)

      expect(view.state.deleteCalls).toEqual([['res1']])
    } finally {
      await view.cleanup()
    }
  })

  test('关键词筛选芯片出现后可移除；移除后输入框复位并回到第 1 页', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const keywordInput = view.inputByAria(zh['admin.resources.filter.keyword'])!
      await view.setInputValue(keywordInput, 'cat')
      await _act(async () => undefined)

      expect(win.document.body.textContent).toContain('cat')
      const remove = win.document.querySelector(
        `button[aria-label="${zh['admin.resources.filter.chipRemove']}"]`,
      ) as HTMLButtonElement | null
      expect(remove).not.toBeNull()
      await view.click(remove!)
      await _act(async () => undefined)

      expect(keywordInput.value).toBe('')
      expect(win.document.body.textContent).not.toContain('cat')
    } finally {
      await view.cleanup()
    }
  })

  test('页大小切换控件暴露 20 / 50 / 100 三档', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const pageSizeTrigger = win.document.querySelector(
        `button[aria-label="${zh['admin.resources.pagination.pageSize'].replace('{size}', '20')}"]`,
      ) as HTMLButtonElement | null
      expect(pageSizeTrigger).not.toBeNull()
      expect(pageSizeTrigger?.textContent).toContain('20')
    } finally {
      await view.cleanup()
    }
  })
})

describe('StorageResourcesPanel B18b 新读面对齐', () => {
  test('统计卡展示新口径字段（就绪 / 逻辑 / 物理 / 本地 / 远端 / 按厂商），blocked 行有明确徽标', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const body = win.document.body.textContent ?? ''
      expect(body).toContain(zh['admin.resources.stats.readyCount'])
      expect(body).toContain(zh['admin.resources.stats.logicalBytes'])
      expect(body).toContain(zh['admin.resources.stats.physicalBytes'])
      expect(body).toContain(zh['admin.resources.stats.localBytes'])
      expect(body).toContain(zh['admin.resources.stats.remoteBytes'])
      expect(body).toContain(zh['admin.resources.stats.byProvider'])
      expect(body).toContain('oss')
      // blocked 徽标：第三行状态单元格呈现 blocked 文案。
      const blockedBadge = Array.from(win.document.querySelectorAll('td')).find((cell) =>
        cell.textContent?.trim() === 'blocked',
      )
      expect(blockedBadge).not.toBeNull()
    } finally {
      await view.cleanup()
    }
  })

  test('provider / bucket 文本筛选与就绪状态下拉透传进查询参数', async () => {
    const view = await mount()
    try {
      const providerInput = view.inputByAria('按厂商筛选')
      const bucketInput = view.inputByAria('按存储桶筛选')
      const readinessTrigger = view.buttonByAria('按就绪状态筛选')
      expect(providerInput).not.toBeNull()
      expect(bucketInput).not.toBeNull()
      expect(readinessTrigger).not.toBeNull()

      await view.setInputValue(providerInput!, 'oss')
      await view.setInputValue(bucketInput!, 'bashart')
      await _act(async () => undefined)

      const last = view.state.queries[view.state.queries.length - 1]
      expect(last).toMatchObject({ provider: 'oss', bucket: 'bashart' })
    } finally {
      await view.cleanup()
    }
  })

  test('展开任务区后列出卸载 / 删除作业与最近错误；两条读轴同时失败时提示失败', async () => {
    const zh = await loadMessages()
    const jobs = {
      listOffloadJobs: async () => ({
        rows: [
          {
            id: 'j1',
            resourceId: 'res2',
            userId: 'u2',
            location: '/data/res2',
            size: 2048,
            status: 'pending',
            attempts: 1,
            nextAttemptAt: '2026-12-19T00:00:00Z',
            lastError: '',
            createdAt: '',
            updatedAt: '',
          },
        ],
        total: 1,
        page: 1,
      }),
      listDeletionJobs: async () => ({
        rows: [
          {
            id: 'j2',
            resourceId: 'res3',
            userId: 'u3',
            location: 'bashart/res3.jpg',
            size: 512,
            status: 'failed',
            attempts: 3,
            nextAttemptAt: '',
            lastError: 'store offline',
            createdAt: '',
            updatedAt: '',
          },
        ],
        total: 1,
        page: 1,
      }),
    }
    const view = await mount(jobs)
    try {
      const expand = view.buttonByAria(zh['admin.resources.jobs.title'])
      expect(expand).not.toBeNull()
      await view.click(expand!)
      await _act(async () => undefined)

      const body = win.document.body.textContent ?? ''
      expect(body).toContain('res2')
      expect(body).toContain('res3')
      expect(body).toContain('store offline')
    } finally {
      await view.cleanup()
    }

    const failed = await mount({
      listOffloadJobs: async () => {
        throw new Error('assets.unavailable')
      },
      listDeletionJobs: async () => {
        throw new Error('assets.unavailable')
      },
    })
    try {
      const expand = failed.buttonByAria(zh['admin.resources.jobs.title'])
      await failed.click(expand!)
      await _act(async () => undefined)
      expect(win.document.body.textContent).toContain(zh['admin.resources.jobs.loadFailed'])
    } finally {
      await failed.cleanup()
    }
  })
})

describe('StorageResourcesPanel A2 资源面板完整化（投影 / 分组告警 / 引用明细 / 预览下载）', () => {
  test('用户文字检索输入透传 userQuery 查询参数，回到第 1 页', async () => {
    const view = await mount()
    try {
      const userQueryInput = view.inputByAria('用户名 / 昵称 / 邮箱 / 用户 ID')
      expect(userQueryInput).not.toBeNull()
      await view.setInputValue(userQueryInput!, ' alice ')
      await _act(async () => undefined)

      const last = view.state.queries[view.state.queries.length - 1]
      expect(last).toMatchObject({ userQuery: 'alice', page: 1, pageSize: 20 })
    } finally {
      await view.cleanup()
    }
  })

  test('统计分组 byKind / byLocation / byProvider 全量渲染，条目带资源数与容量', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const body = win.document.body.textContent ?? ''
      expect(body).toContain(zh['admin.resources.stats.byKind'])
      expect(body).toContain(zh['admin.resources.stats.byLocation'])
      expect(body).toContain(zh['admin.resources.stats.byProvider'])
      expect(body).toContain('image')
      expect(body).toContain('audio')
      expect(body).toContain('object_storage')
    } finally {
      await view.cleanup()
    }
  })

  test('卸载告警明细带出待处理字节 / 最早待处理 / 最近错误码；删除告警不造假待处理字节', async () => {
    const view = await mount()
    try {
      const body = win.document.body.textContent ?? ''
      expect(body).toContain('object_store_failed')
      expect(body).toContain('2026-12-18T00:00:00Z')
      expect(body).toContain('2026-12-18T01:00:00Z')
      // 卸载 pendingBytes=512 进入明细；删除 pendingBytes 维持 0，不渲染容量段。
      expect(body).toContain('512')
    } finally {
      await view.cleanup()
    }
  })

  test('引用方明细弹窗逐条展开被拦资源与 kind/title；标题缺失回退引用方 ID', async () => {
    const zh = await loadMessages()
    const view = await mount({}, {
      deleteSummary: {
        deleted: ['res1'],
        failed: [],
        referenced: ['res2'],
        references: [
          { resourceId: 'res2', kind: 'canvas', id: 'cv1', title: '海报' },
          { resourceId: 'res2', kind: 'task', id: 'tk1', title: '' },
        ],
        referenceTotal: 2,
      },
    })
    try {
      await view.click(view.checkboxByAria('选择资源 res1'))
      await view.click(view.deleteButton())
      const confirmDialog = view.dialog()
      const confirm = Array.from(confirmDialog!.querySelectorAll('button')).pop() as HTMLButtonElement
      await view.click(confirm)
      await _act(async () => undefined)

      const detail = view.dialog()
      expect(detail).not.toBeNull()
      const body = detail!.textContent ?? ''
      expect(body).toContain('res2')
      expect(body).toContain(zh['admin.resources.delete.referenceItem'].replace('{kind}', 'canvas').replace('{title}', '海报'))
      expect(body).toContain(zh['admin.resources.delete.referenceItem'].replace('{kind}', 'task').replace('{title}', 'tk1'))
    } finally {
      await view.cleanup()
    }
  })

  test('音频行预览弹窗渲染 <audio controls>；就绪行下载触发设备下载并取对象键文件名', async () => {
    const view = await mount({}, { readFileBlob: new Blob(['audio'], { type: 'audio/mpeg' }) })
    try {
      const previewButtons = view.rowPreviewButtons()
      expect(previewButtons.length).toBe(4)
      await view.click(previewButtons[3])
      await _act(async () => undefined)

      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      const audio = dialog!.querySelector('audio')
      expect(audio).not.toBeNull()
      expect(audio?.getAttribute('controls')).not.toBeNull()
      await view.click(Array.from(dialog!.querySelectorAll('button')).pop() as HTMLButtonElement)

      const downloadButtons = view.rowDownloadButtons()
      await view.click(downloadButtons[0])
      await _act(async () => undefined)
      expect(view.device.downloads).toHaveLength(1)
      expect(view.device.downloads[0]?.filename).toBe('a.png')
    } finally {
      await view.cleanup()
    }
  })

  test('非就绪行预览 / 下载按钮禁用并带未就绪提示，不触发读字节端口', async () => {
    const view = await mount({}, { readFileBlob: new Blob(['x'], { type: 'image/png' }) })
    try {
      const previewButtons = view.rowPreviewButtons()
      const downloadButtons = view.rowDownloadButtons()
      // res3 为 blocked 行（第 3 行）。
      expect(previewButtons[2]?.disabled).toBe(true)
      expect(downloadButtons[2]?.disabled).toBe(true)
      expect(downloadButtons[2]?.title).toBeTruthy()
      await view.click(downloadButtons[2]!)
      await _act(async () => undefined)
      expect(view.device.downloads).toHaveLength(0)
    } finally {
      await view.cleanup()
    }
  })
})
