import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { createUnavailableAssetsPorts } from '../api/unavailable-ports'
import type { AssetCapabilityFlags, AssetsPorts } from '../model/ports'
import {
  EMPTY_FACTS,
  unknownQuota,
  type AssetFilter,
  type AssetFolder,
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

interface Deferred<T> {
  promise: Promise<T>
  resolve: (value: T) => void
  reject: (reason?: unknown) => void
}

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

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

const LIBRARY_FLAGS: AssetCapabilityFlags = {
  ...createUnavailableAssetsPorts().capabilities,
  library: true,
  lifecycle: true,
}

function emptyPage(): AssetPage {
  return { items: [], total: 0, page: 1, pageSize: 20 }
}

function emptyFolderPage(): AssetFolderPage {
  return { items: [], total: 0, page: 1, pageSize: 20 }
}

function fakePorts(capabilities: AssetCapabilityFlags = LIBRARY_FLAGS, overrides: Partial<AssetsPorts> = {}) {
  const listPending: Deferred<AssetPage>[] = []
  const foldersPending: Deferred<AssetFolderPage>[] = []
  const quotaPending: Deferred<QuotaStatus>[] = []
  const listCalls: AssetFilter[] = []
  const folderCalls: (AssetFolderQuery | undefined)[] = []
  const base = createUnavailableAssetsPorts()
  const ports: AssetsPorts = {
    ...base,
    available: true,
    capabilities,
    catalog: {
      list: (filter) => {
        listCalls.push(filter)
        const d = deferred<AssetPage>()
        listPending.push(d)
        return d.promise
      },
      folders: (query) => {
        folderCalls.push(query)
        const d = deferred<AssetFolderPage>()
        foldersPending.push(d)
        return d.promise
      },
    },
    quota: {
      status: () => {
        const d = deferred<QuotaStatus>()
        quotaPending.push(d)
        return d.promise
      },
    },
    ...overrides,
  }
  return { ports, listPending, foldersPending, quotaPending, listCalls, folderCalls }
}

interface Page {
  host: HTMLDivElement
  root: { unmount: () => void }
  act: (callback: () => void | Promise<void>) => Promise<void>
}

async function renderPage(ports: AssetsPorts): Promise<Page> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const { AssetsPage } = await import('./assets-page')
  await initI18n()
  await changeLocale('zh-CN')

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(TooltipProvider, null, createElement(AssetsPage, { ports })))
  })
  return { host: host as unknown as HTMLDivElement, root, act }
}

function buttonByText(host: HTMLElement, text: string): HTMLButtonElement | null {
  const button = [...host.querySelectorAll('button')].find((item) => item.textContent?.trim() === text)
  return (button as HTMLButtonElement | undefined) ?? null
}

describe('AssetsPage 加载统计 / 错误态', () => {
  test('加载中：不渲染 0% 进度条，显示统计中文案；成功后恢复进度条与素材卡片', async () => {
    const zh = (await import('../messages/zh-CN')).default
    const fx = fakePorts()
    const page = await renderPage(fx.ports)
    try {
      expect(page.host.querySelector('[role="progressbar"]')).toBeNull()
      expect(page.host.textContent).toContain(zh['assets.storage.counting'])
      expect(page.host.querySelector('[role="status"]')).not.toBeNull()

      await page.act(async () => {
        fx.listPending[0]!.resolve({ items: [assetFixture()], total: 1, page: 1, pageSize: 20 })
        fx.foldersPending[0]!.resolve(emptyFolderPage())
        fx.quotaPending[0]!.resolve(unknownQuota())
      })
      expect(page.host.querySelector('[role="progressbar"]')).not.toBeNull()
      expect(page.host.querySelector('[data-asset-id="a1"]')).not.toBeNull()

      // 真实列表已通，但上传 / 编辑 / 文件动作 / 扩容 / ARK 未接：按钮必须诚实 disabled。
      for (const text of [
        zh['assets.toolbar.new'],
        zh['assets.toolbar.batchUpload'],
        zh['assets.toolbar.ark'],
        zh['assets.toolbar.more'],
        zh['assets.storage.expand'],
      ]) {
        const button = buttonByText(page.host, text)
        expect(button).not.toBeNull()
        expect(button?.disabled).toBe(true)
      }
      // 服务端支持的筛选与排序保持可用。
      const search = page.host.querySelector('input[aria-label]') as HTMLInputElement | null
      expect(search?.disabled).toBe(false)
      // 初始请求真实携带默认过滤条件：活跃列表 + 默认排序 + 分页。
      expect(fx.listCalls[0]).toMatchObject({
        trashed: false,
        sort: 'created_at_desc',
        page: 1,
        pageSize: 20,
      })
      // 文件夹按分页查询拉取（首屏 root 之外的全量目录页）。
      expect(fx.folderCalls[0]).toEqual({ page: 1, pageSize: 100 })
    } finally {
      await page.act(async () => page.root.unmount())
      page.host.remove()
    }
  })

  test('读取失败：错误区 + 重试按钮；重试成功后素材恢复', async () => {
    const zh = (await import('../messages/zh-CN')).default
    const fx = fakePorts()
    const page = await renderPage(fx.ports)
    try {
      await page.act(async () => {
        fx.listPending[0]!.reject(new Error('boom'))
        fx.foldersPending[0]!.resolve(emptyFolderPage())
        fx.quotaPending[0]!.resolve(unknownQuota())
      })
      expect(page.host.querySelector('[role="alert"]')).not.toBeNull()
      expect(page.host.textContent).toContain(zh['assets.error.loadFailed'])

      const retry = buttonByText(page.host, zh['assets.common.retry'])
      expect(retry).not.toBeNull()

      await page.act(async () => {
        retry?.click()
      })
      await page.act(async () => {
        fx.listPending[1]!.resolve({ items: [assetFixture()], total: 1, page: 1, pageSize: 20 })
        fx.foldersPending[1]!.resolve(emptyFolderPage())
        fx.quotaPending[1]!.resolve(unknownQuota())
      })
      expect(page.host.querySelector('[role="alert"]')).toBeNull()
      expect(page.host.querySelector('[data-asset-id="a1"]')).not.toBeNull()
    } finally {
      await page.act(async () => page.root.unmount())
      page.host.remove()
    }
  })

  test('切到回收站按 trashed=true 重新拉取；回收站空态与真实空列表一致', async () => {
    const zh = (await import('../messages/zh-CN')).default
    const fx = fakePorts()
    const page = await renderPage(fx.ports)
    try {
      await page.act(async () => {
        fx.listPending[0]!.resolve({ items: [assetFixture()], total: 1, page: 1, pageSize: 20 })
        fx.foldersPending[0]!.resolve(emptyFolderPage())
        fx.quotaPending[0]!.resolve(unknownQuota())
      })
      const trashToggle = buttonByText(page.host, zh['assets.filter.recycleBin'])
      expect(trashToggle?.disabled).toBe(false)

      await page.act(async () => {
        trashToggle?.click()
      })
      expect(fx.listCalls.at(-1)).toMatchObject({ trashed: true, page: 1 })
      // 切到回收站会先取消旧请求并进入加载态，然后以回收站列表响应渲染。
      expect(page.host.querySelector('[role="status"]')).not.toBeNull()
      await page.act(async () => {
        fx.listPending[1]!.resolve(emptyPage())
        fx.foldersPending[1]!.resolve(emptyFolderPage())
        fx.quotaPending[1]!.resolve(unknownQuota())
      })
      expect(page.host.textContent).toContain(zh['assets.empty.trashTitle'])
    } finally {
      await page.act(async () => page.root.unmount())
      page.host.remove()
    }
  })

  test('回收站行展示删除重试态与失败原因（真实字段，不隐藏失败）', async () => {
    const zh = (await import('../messages/zh-CN')).default
    const fx = fakePorts()
    const page = await renderPage(fx.ports)
    try {
      await page.act(async () => {
        fx.listPending[0]!.resolve({
          items: [
            assetFixture({
              id: 'r-del',
              status: 'trash',
              trashedAt: 1000,
              deletionPending: true,
              deletionError: 'store offline',
            }),
          ],
          total: 1,
          page: 1,
          pageSize: 20,
        })
        fx.foldersPending[0]!.resolve(emptyFolderPage())
        fx.quotaPending[0]!.resolve(unknownQuota())
      })
      expect(page.host.textContent).toContain(zh['assets.card.unnamed'])
      expect(page.host.textContent).toContain(zh['assets.trash.deletionPending'])
      expect(page.host.textContent).toContain('store offline')
      expect(page.host.textContent).toContain('r-del')
    } finally {
      await page.act(async () => page.root.unmount())
      page.host.remove()
    }
  })

  test('单击素材后批量条出现；移入回收站调用真实 deletion.trash 并重拉列表', async () => {
    const zh = (await import('../messages/zh-CN')).default
    const trashCalls: string[][] = []
    const fx = fakePorts(LIBRARY_FLAGS, {
      deletion: {
        trash: async (ids) => {
          trashCalls.push(ids)
          return {
            trashed: [...ids],
            failed: [],
            referenced: [],
            notFound: [],
            outcomes: ids.map((id) => ({ resourceId: id, outcome: 'trashed', reason: '' })),
          }
        },
        restore: async () => ({ restored: [], failed: [], notFound: [], outcomes: [] }),
        purge: async () => ({ deleted: [], failed: [], referenced: [], notFound: [], outcomes: [] }),
      },
    })
    const page = await renderPage(fx.ports)
    try {
      await page.act(async () => {
        fx.listPending[0]!.resolve({ items: [assetFixture()], total: 1, page: 1, pageSize: 20 })
        fx.foldersPending[0]!.resolve(emptyFolderPage())
        fx.quotaPending[0]!.resolve(unknownQuota())
      })
      const card = page.host.querySelector('[data-asset-id="a1"]') as HTMLElement | null
      expect(card).not.toBeNull()
      await page.act(async () => {
        card?.click()
      })
      expect(page.host.textContent).toContain(zh['assets.drawer.title'])
      expect(page.host.textContent).toContain('已选 1 项')

      const trashButton = buttonByText(page.host, zh['assets.selection.trash'])
      expect(trashButton?.disabled).toBe(false)
      await page.act(async () => {
        trashButton?.click()
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(trashCalls).toEqual([['a1']])
      // 操作成功后触发真实重拉；列表返回空 → 展示空态。
      expect(fx.listCalls.length).toBeGreaterThanOrEqual(2)
      await page.act(async () => {
        fx.listPending[1]!.resolve(emptyPage())
        fx.foldersPending[1]!.resolve(emptyFolderPage())
        fx.quotaPending[1]!.resolve(unknownQuota())
      })
      expect(page.host.querySelector('[data-asset-id="a1"]')).toBeNull()
      expect(page.host.textContent).toContain(zh['assets.empty.libraryTitle'])
    } finally {
      await page.act(async () => page.root.unmount())
      page.host.remove()
    }
  })

  test('写操作被拒绝时显示分类化失败信息，不伪造成功', async () => {
    const zh = (await import('../messages/zh-CN')).default
    const fx = fakePorts(LIBRARY_FLAGS, {
      deletion: {
        trash: async () => {
          throw new Error('permission denied')
        },
        restore: async () => ({ restored: [], failed: [], notFound: [], outcomes: [] }),
        purge: async () => ({ deleted: [], failed: [], referenced: [], notFound: [], outcomes: [] }),
      },
    })
    const page = await renderPage(fx.ports)
    try {
      await page.act(async () => {
        fx.listPending[0]!.resolve({ items: [assetFixture()], total: 1, page: 1, pageSize: 20 })
        fx.foldersPending[0]!.resolve(emptyFolderPage())
        fx.quotaPending[0]!.resolve(unknownQuota())
      })
      const card = page.host.querySelector('[data-asset-id="a1"]') as HTMLElement | null
      await page.act(async () => {
        card?.click()
      })
      const trashButton = buttonByText(page.host, zh['assets.selection.trash'])
      await page.act(async () => {
        trashButton?.click()
        await Promise.resolve()
        await Promise.resolve()
      })
      const alert = page.host.querySelector('[role="alert"]')
      expect(alert).not.toBeNull()
      expect(alert?.textContent).toContain('permission denied')
      // 未成功时不把行从列表移除。
      expect(page.host.querySelector('[data-asset-id="a1"]')).not.toBeNull()
    } finally {
      await page.act(async () => page.root.unmount())
      page.host.remove()
    }
  })
})
