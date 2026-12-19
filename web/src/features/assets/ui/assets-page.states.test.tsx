import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { createUnavailableAssetsPorts } from '../api/unavailable-ports'
import type { AssetsPorts } from '../model/ports'
import { EMPTY_FACTS, unknownQuota, type AssetFolder, type AssetItem, type QuotaStatus } from '../model/types'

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

function assetFixture(): AssetItem {
  return {
    id: 'a1',
    ref: { resourceId: 'r1', version: null },
    kind: 'image',
    name: 'Asset One',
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
  }
}

function fakePorts() {
  const listPending: Deferred<AssetItem[]>[] = []
  const foldersPending: Deferred<AssetFolder[]>[] = []
  const quotaPending: Deferred<QuotaStatus>[] = []
  const base = createUnavailableAssetsPorts()
  const ports: AssetsPorts = {
    ...base,
    available: true,
    catalog: {
      list: () => {
        const d = deferred<AssetItem[]>()
        listPending.push(d)
        return d.promise
      },
      folders: () => {
        const d = deferred<AssetFolder[]>()
        foldersPending.push(d)
        return d.promise
      },
      get: base.catalog.get,
    },
    quota: {
      status: () => {
        const d = deferred<QuotaStatus>()
        quotaPending.push(d)
        return d.promise
      },
    },
  }
  return { ports, listPending, foldersPending, quotaPending }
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
        fx.listPending[0]!.resolve([assetFixture()])
        fx.foldersPending[0]!.resolve([])
        fx.quotaPending[0]!.resolve(unknownQuota())
      })
      expect(page.host.querySelector('[role="progressbar"]')).not.toBeNull()
      expect(page.host.querySelector('[data-asset-id="a1"]')).not.toBeNull()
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
        fx.foldersPending[0]!.resolve([])
        fx.quotaPending[0]!.resolve(unknownQuota())
      })
      expect(page.host.querySelector('[role="alert"]')).not.toBeNull()
      expect(page.host.textContent).toContain(zh['assets.error.loadFailed'])

      const retry = [...page.host.querySelectorAll('button')].find(
        (button) => button.textContent === zh['assets.common.retry'],
      )
      expect(retry).not.toBeNull()

      await page.act(async () => {
        retry?.click()
      })
      await page.act(async () => {
        fx.listPending[1]!.resolve([assetFixture()])
        fx.foldersPending[1]!.resolve([])
        fx.quotaPending[1]!.resolve(unknownQuota())
      })
      expect(page.host.querySelector('[role="alert"]')).toBeNull()
      expect(page.host.querySelector('[data-asset-id="a1"]')).not.toBeNull()
    } finally {
      await page.act(async () => page.root.unmount())
      page.host.remove()
    }
  })
})
