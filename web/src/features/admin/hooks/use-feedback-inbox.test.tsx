import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AdminPorts } from '../model/ports'
import type {
  AdminFeedbackHandleDraft,
  AdminFeedbackPage,
  AdminFeedbackQuery,
  AdminFeedbackRow,
} from '../model/types'

/**
 * `use-feedback-inbox` 窄测：
 * - 列表读轴按当前筛选分页读取，失败落 unavailable，不当作空收件箱；
 * - 关键字 / 状态 / 类型筛选变更回到第一页并把筛选下发给读轴；
 * - 处置草稿（状态 + 内部备注 + 可见回复）经写轴提交，成功后半刷新；失败分类化回执不伪造成功；
 * - 删除走可选删除轴：未接通时确认流程为空操作；本地计数按当前行状态派生，词表外不入桶。
 */

const win = new Window({ url: 'http://localhost:5274/admin/feedback' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.IS_REACT_ACT_ENVIRONMENT = true

type Controller = ReturnType<typeof import('./use-feedback-inbox').useFeedbackInbox>
type ReactModule = typeof import('react')

let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: typeof import('react-dom/client')['createRoot']
let useFeedbackInboxHook: typeof import('./use-feedback-inbox').useFeedbackInbox

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useFeedbackInbox: useFeedbackInboxHook } = await import('./use-feedback-inbox'))
})

function makeRow(over: Partial<AdminFeedbackRow> = {}): AdminFeedbackRow {
  return {
    id: 'fb-1',
    user_id: 'u-1',
    user_name: 'alice',
    user_email: 'alice@example.com',
    contact: 'alice@example.com',
    title: '导出失败',
    content: '点击导出没有反应',
    kind: 'bug',
    status: 'pending',
    attachment_resource_ids: [],
    created_at: '2026-12-23T00:00:00Z',
    updated_at: '2026-12-23T00:00:00Z',
    ...over,
  }
}

function makePage(rows: AdminFeedbackRow[]): AdminFeedbackPage {
  return { items: rows, total: rows.length, page: 1, page_size: 20 }
}

interface FakePorts {
  listFeedbacks?: (query: AdminFeedbackQuery) => Promise<AdminFeedbackPage | null>
  handleFeedback?: (
    id: string,
    draft: AdminFeedbackHandleDraft,
  ) => Promise<{ ok: true; row: AdminFeedbackRow } | { ok: false; kind: string; message: string }>
  deleteFeedback?: (id: string) => Promise<{ ok: true } | { ok: false; kind: string; message: string }>
}

function fakePorts(over: FakePorts): AdminPorts {
  return over as unknown as AdminPorts
}

async function renderHook(ports: AdminPorts) {
  const probe: { current: Controller | null } = { current: null }
  function Harness() {
    probe.current = useFeedbackInboxHook(ports)
    return null
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(Harness))
  })
  await act(async () => {
    await Promise.resolve()
  })
  return {
    get: () => {
      if (probe.current === null) throw new Error('hook not mounted')
      return probe.current
    },
    unmount: () => {
      root.unmount()
      host.remove()
    },
  }
}

describe('use-feedback-inbox：读取与筛选', () => {
  test('一次读取列表，本地计数按状态派生；词表外状态不入桶', async () => {
    const page = makePage([
      makeRow({ id: 'a', status: 'pending' }),
      makeRow({ id: 'b', status: 'closed' }),
      makeRow({ id: 'c', status: 'archived' }),
    ])
    const queries: AdminFeedbackQuery[] = []
    const ports = fakePorts({
      listFeedbacks: async (query) => {
        queries.push(query)
        return page
      },
    })
    const harness = await renderHook(ports)

    expect(harness.get().status).toBe('ready')
    expect(harness.get().rows).toHaveLength(3)
    expect(harness.get().counts).toEqual({ pending: 1, processing: 0, resolved: 0, closed: 1 })
    expect(queries).toHaveLength(1)
    harness.unmount()
  })

  test('读轴返回 null 落 unavailable，不把失败当成空收件箱', async () => {
    const ports = fakePorts({ listFeedbacks: async () => null })
    const harness = await renderHook(ports)

    expect(harness.get().status).toBe('unavailable')
    expect(harness.get().rows).toHaveLength(0)
    harness.unmount()
  })

  test('关键字 / 状态 / 类型筛选变更回到第一页并下发读轴', async () => {
    const queries: AdminFeedbackQuery[] = []
    const ports = fakePorts({
      listFeedbacks: async (query) => {
        queries.push(query)
        return makePage([makeRow()])
      },
    })
    const harness = await renderHook(ports)

    await act(async () => {
      harness.get().setKeywordFilter('导出')
    })
    expect(queries.at(-1)?.keyword).toBe('导出')
    expect(queries.at(-1)?.page).toBe(1)

    await act(async () => {
      harness.get().setStatusFilter('resolved')
    })
    expect(queries.at(-1)?.status).toBe('resolved')

    await act(async () => {
      harness.get().setKindFilter('feature')
    })
    expect(queries.at(-1)?.kind).toBe('feature')
    harness.unmount()
  })
})

describe('use-feedback-inbox：处置与删除', () => {
  test('提交处置把状态 + 内部备注 + 可见回复下发写轴，成功后半刷新', async () => {
    const handled: Array<{ id: string; draft: AdminFeedbackHandleDraft }> = []
    let reads = 0
    const ports = fakePorts({
      listFeedbacks: async () => {
        reads += 1
        return makePage([makeRow()])
      },
      handleFeedback: async (id, draft) => {
        handled.push({ id, draft })
        return { ok: true, row: makeRow({ status: 'resolved' }) }
      },
    })
    const harness = await renderHook(ports)
    const row = harness.get().rows[0]!

    await act(async () => {
      harness.get().openHandle(row)
    })
    await act(async () => {
      harness.get().setDraftNote('内部备注')
    })
    await act(async () => {
      harness.get().setDraftReply('答复给用户')
    })
    await act(async () => {
      harness.get().submit()
    })

    expect(handled).toHaveLength(1)
    expect(handled[0]?.draft).toEqual({ status: 'pending', note: '内部备注', reply: '答复给用户' })
    expect(harness.get().selected).toBeNull()
    expect(reads).toBe(2)
    harness.unmount()
  })

  test('写轴失败（forbidden）保留抽屉并展示分类化回执，不伪造成功', async () => {
    const ports = fakePorts({
      listFeedbacks: async () => makePage([makeRow()]),
      handleFeedback: async () => ({ ok: false, kind: 'forbidden', message: 'no permission' }),
    })
    const harness = await renderHook(ports)
    const row = harness.get().rows[0]!

    await act(async () => {
      harness.get().openHandle(row)
    })
    await act(async () => {
      harness.get().submit()
    })

    expect(harness.get().selected).not.toBeNull()
    expect(harness.get().notice?.tone).toBe('warning')
    harness.unmount()
  })

  test('删除：可选轴未接通时确认流程为空操作；接通后调用并刷新', async () => {
    const deletes: string[] = []
    let reads = 0
    const ports = fakePorts({
      listFeedbacks: async () => {
        reads += 1
        return makePage([makeRow()])
      },
      deleteFeedback: async (id) => {
        deletes.push(id)
        return { ok: true }
      },
    })
    const harness = await renderHook(ports)
    const row = harness.get().rows[0]!

    await act(async () => {
      harness.get().requestDelete(row)
    })
    expect(harness.get().deleteTarget).toEqual(row)
    await act(async () => {
      harness.get().cancelDelete()
    })
    expect(harness.get().deleteTarget).toBeNull()

    await act(async () => {
      harness.get().requestDelete(row)
    })
    await act(async () => {
      harness.get().confirmDelete()
    })
    expect(deletes).toEqual(['fb-1'])
    expect(reads).toBe(2)
    harness.unmount()
  })
})
