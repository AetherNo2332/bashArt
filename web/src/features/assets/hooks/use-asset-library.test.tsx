import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { createUnavailableAssetsPorts } from '../api/unavailable-ports'
import type { AssetsPorts } from '../model/ports'
import {
  EMPTY_FACTS,
  emptyFilter,
  type AssetFilter,
  type AssetFolderPage,
  type AssetFolderQuery,
  type AssetItem,
  type AssetPage,
  type QuotaStatus,
} from '../model/types'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLDivElement = win.HTMLDivElement
scope.Element = win.Element
scope.Node = win.Node
scope.DocumentFragment = win.DocumentFragment
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) => setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

function assetFixture(overrides: Partial<AssetItem> = {}): AssetItem {
  return {
    id: 'a1',
    ref: { resourceId: 'a1', version: null },
    kind: 'image',
    name: '',
    category: '',
    tags: [],
    folderId: null,
    source: '',
    note: '',
    arkAssetId: null,
    status: 'active',
    facts: EMPTY_FACTS,
    createdAt: 0,
    updatedAt: 0,
    trashedAt: null,
    deletionPending: false,
    deletionError: '',
    ...overrides,
  }
}

function page(items: AssetItem[] = [], total = items.length, p = 1, size = 20): AssetPage {
  return { items, total, page: p, pageSize: size }
}

function folderPage(items: AssetFolderPage['items'] = []): AssetFolderPage {
  return { items, total: items.length, page: 1, pageSize: 100 }
}

const knownQuota: QuotaStatus = {
  known: true,
  usedBytes: 10,
  grantedBytes: 100,
  reservedBytes: 0,
  dailyUsedBytes: 0,
  dailyBudgetBytes: 0,
  overLimit: false,
  graceExpired: false,
}

interface Fake {
  ports: AssetsPorts
  listCalls: AssetFilter[]
  folderCalls: (AssetFolderQuery | undefined)[]
  quotaCalls: number
  setList: (handler: (filter: AssetFilter) => Promise<AssetPage>) => void
  setQuota: (handler: () => Promise<QuotaStatus>) => void
}

function fakePorts(accountScope = 'u1'): Fake {
  const listCalls: AssetFilter[] = []
  const folderCalls: (AssetFolderQuery | undefined)[] = []
  let listHandler: (filter: AssetFilter) => Promise<AssetPage> = async () => page([assetFixture()])
  let quotaHandler: () => Promise<QuotaStatus> = async () => knownQuota
  const state = { quotaCalls: 0 }
  const base = createUnavailableAssetsPorts()
  const ports: AssetsPorts = {
    ...base,
    available: true,
    accountScope,
    capabilities: { ...base.capabilities, library: true, lifecycle: true },
    catalog: {
      list: (filter) => {
        listCalls.push(filter)
        return listHandler(filter)
      },
      folders: (query) => {
        folderCalls.push(query)
        return Promise.resolve(folderPage())
      },
    },
    quota: {
      status: () => {
        state.quotaCalls += 1
        return quotaHandler()
      },
    },
  }
  return {
    ports,
    listCalls,
    folderCalls,
    get quotaCalls() {
      return state.quotaCalls
    },
    setList: (handler) => {
      listHandler = handler
    },
    setQuota: (handler) => {
      quotaHandler = handler
    },
  }
}

async function flush(act: (cb: () => Promise<void>) => Promise<void>) {
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })
}

async function renderHook(ports: AssetsPorts) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { useAssetLibrary } = await import('./use-asset-library')
  type Api = ReturnType<typeof useAssetLibrary>
  let latest: Api | null = null
  function Probe({ next }: { next: AssetsPorts }) {
    latest = useAssetLibrary(next)
    return null
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(Probe, { next: ports }))
  })
  await flush(act)
  return {
    get api(): Api {
      if (latest === null) throw new Error('hook not rendered')
      return latest
    },
    act,
    flush: () => flush(act),
    rerender: async (next: AssetsPorts) => {
      await act(async () => {
        root.render(createElement(Probe, { next }))
      })
      await flush(act)
    },
    unmount: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
  }
}

describe('useAssetLibrary', () => {
  test('available=true 时真实发起 list / folders / quota；使用默认筛选与分页', async () => {
    const fx = fakePorts()
    const view = await renderHook(fx.ports)
    try {
      expect(fx.listCalls).toHaveLength(1)
      expect(fx.listCalls[0]).toEqual(emptyFilter())
      expect(fx.folderCalls[0]).toEqual({ page: 1, pageSize: 100 })
      expect(fx.quotaCalls).toBe(1)
      expect(view.api.items).toHaveLength(1)
      expect(view.api.items[0]?.id).toBe('a1')
      expect(view.api.total).toBe(1)
      expect(view.api.quota.known).toBe(true)
      expect(view.api.loading).toBe(false)
      expect(view.api.error).toBeNull()
    } finally {
      await view.unmount()
    }
  })

  test('筛选变化重置到第 1 页并重拉；翻页保持其它条件；回收站切到 trashed 列表', async () => {
    const fx = fakePorts()
    const view = await renderHook(fx.ports)
    try {
      await view.act(async () => {
        view.api.setFilter({ keyword: 'hero', kind: 'image' })
      })
      await view.flush()
      expect(fx.listCalls.at(-1)).toMatchObject({ keyword: 'hero', kind: 'image', page: 1, trashed: false })

      await view.act(async () => {
        view.api.setFilter({ page: 2 })
      })
      await view.flush()
      expect(fx.listCalls.at(-1)).toMatchObject({ keyword: 'hero', kind: 'image', page: 2, trashed: false })

      await view.act(async () => {
        view.api.setFilter({ sort: 'stored_bytes_desc' })
      })
      await view.flush()
      expect(fx.listCalls.at(-1)).toMatchObject({
        keyword: 'hero',
        kind: 'image',
        sort: 'stored_bytes_desc',
        page: 1,
      })

      await view.act(async () => {
        view.api.setFilter({ trashed: true })
      })
      await view.flush()
      expect(fx.listCalls.at(-1)).toMatchObject({ trashed: true, page: 1 })
    } finally {
      await view.unmount()
    }
  })

  test('后端没有 summary 字段时按空证据展示：额外 category / folderId 本地收窄只认真实归属', async () => {
    const fx = fakePorts()
    // 当前 Resource 映射：category 为空、folderId 为 null；任何伪装筛选都不会假命中。
    const view = await renderHook(fx.ports)
    try {
      await view.act(async () => {
        view.api.setFilter({ category: 'portrait' })
      })
      await view.flush()
      expect(view.api.filtered).toEqual([])
      await view.act(async () => {
        view.api.setFilter({ category: null, folderId: 'f1' })
      })
      await view.flush()
      expect(view.api.filtered).toEqual([])
      // 原始服务端条目仍保留。
      expect(view.api.items).toHaveLength(1)
    } finally {
      await view.unmount()
    }
  })

  test('reload 重新拉取；读取失败清空列表并暴露 error，重试成功恢复', async () => {
    const fx = fakePorts()
    fx.setList(async () => {
      throw new Error('offline')
    })
    const view = await renderHook(fx.ports)
    try {
      expect(view.api.error).toBe('offline')
      expect(view.api.items).toEqual([])
      expect(view.api.total).toBe(0)
      expect(view.api.loading).toBe(false)
      expect(fx.listCalls).toHaveLength(1)

      fx.setList(async () => page([assetFixture({ id: 'a2' })]))
      await view.act(async () => {
        view.api.reload()
      })
      await view.flush()
      expect(view.api.error).toBeNull()
      expect(view.api.items.map((item) => item.id)).toEqual(['a2'])
      expect(fx.listCalls).toHaveLength(2)
    } finally {
      await view.unmount()
    }
  })

  test('账号切换（accountScope 变化）重建请求并丢弃旧账号条目', async () => {
    const first = fakePorts('user-a')
    first.setList(async () => page([assetFixture({ id: 'from-a' })]))
    const view = await renderHook(first.ports)
    try {
      expect(view.api.items.map((item) => item.id)).toEqual(['from-a'])

      const second = fakePorts('user-b')
      second.setList(async () => page([assetFixture({ id: 'from-b' })]))
      await view.rerender(second.ports)
      expect(view.api.items.map((item) => item.id)).toEqual(['from-b'])
      expect(view.api.items.some((item) => item.id === 'from-a')).toBe(false)
      expect(second.listCalls).toHaveLength(1)
    } finally {
      await view.unmount()
    }
  })

  test('available=false 的 fallback 不发请求，保持诚实未知配额与空列表', async () => {
    const base = createUnavailableAssetsPorts()
    const calls: unknown[] = []
    const ports: AssetsPorts = {
      ...base,
      catalog: {
        list: async (filter) => {
          calls.push(filter)
          return page()
        },
        folders: async () => folderPage(),
      },
    }
    const view = await renderHook(ports)
    try {
      expect(calls).toEqual([])
      expect(view.api.items).toEqual([])
      expect(view.api.quota.known).toBe(false)
      expect(view.api.loading).toBe(false)
    } finally {
      await view.unmount()
    }
  })
})
