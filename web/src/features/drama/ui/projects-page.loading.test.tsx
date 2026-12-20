import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { DramaProjectReadPort } from '../model/ports'
import type { DramaProject } from '../model/types'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLDivElement = win.HTMLDivElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.Element = win.Element
scope.Node = win.Node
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

interface ReadFixture {
  port: DramaProjectReadPort
  pending: Deferred<DramaProject[]>[]
}

function fakeRead(): ReadFixture {
  const pending: Deferred<DramaProject[]>[] = []
  const port: DramaProjectReadPort = {
    listProjects: () => {
      const d = deferred<DramaProject[]>()
      pending.push(d)
      return d.promise
    },
    getProject: async () => null,
  }
  return { port, pending }
}

function project(id: string, title: string): DramaProject {
  return {
    id,
    title,
    status: 'running',
    ratio: '9:16',
    style: '',
    updatedAt: 0,
    doneEpisodes: 0,
    totalEpisodes: 1,
    thumbnails: [],
    draft: false,
  }
}

interface Page {
  host: HTMLDivElement
  root: { unmount: () => void }
  act: (callback: () => void | Promise<void>) => Promise<void>
}

async function renderPage(read: DramaProjectReadPort): Promise<Page> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const { ProjectsPage } = await import('./projects-page')
  await initI18n()
  await changeLocale('zh-CN')

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        QueryClientProvider,
        { client: new QueryClient() },
        createElement(TooltipProvider, null, createElement(ProjectsPage, { projectRead: read })),
      ),
    )
  })
  return { host: host as unknown as HTMLDivElement, root, act }
}

describe('ProjectsPage 加载 / 错误态', () => {
  test('首次加载中：显示加载状态区，不闪现空态；成功后落列表', async () => {
    const zh = (await import('../messages/zh-CN')).default
    const fx = fakeRead()
    const page = await renderPage(fx.port)
    try {
      expect(page.host.querySelector('[role="status"]')).not.toBeNull()
      expect(page.host.querySelector('[role="alert"]')).toBeNull()
      expect(page.host.textContent).toContain(zh['drama.list.loading'])
      expect(page.host.textContent).not.toContain(zh['drama.list.empty.title'])

      await page.act(async () => {
        fx.pending[0]!.resolve([project('p1', 'Demo Project')])
        await Bun.sleep(10)
      })
      expect(page.host.querySelector('[role="status"]')).toBeNull()
      expect(page.host.textContent).toContain('Demo Project')
    } finally {
      await page.act(async () => page.root.unmount())
      page.host.remove()
    }
  })

  test('读取失败：错误区 + 重试按钮；重试成功后列表恢复', async () => {
    const zh = (await import('../messages/zh-CN')).default
    const fx = fakeRead()
    const page = await renderPage(fx.port)
    try {
      await page.act(async () => {
        fx.pending[0]!.reject(new Error('boom'))
        await Bun.sleep(10)
      })
      expect(page.host.querySelector('[role="alert"]')).not.toBeNull()
      expect(page.host.textContent).toContain(zh['drama.list.loadFailed'])

      const retry = [...page.host.querySelectorAll('button')].find(
        (button) => button.textContent === zh['drama.list.retry'],
      )
      expect(retry).not.toBeNull()

      await page.act(async () => {
        retry?.click()
      })
      await page.act(async () => {
        fx.pending[1]!.resolve([project('p9', 'Recovered Project')])
        await Bun.sleep(10)
      })
      expect(page.host.querySelector('[role="alert"]')).toBeNull()
      expect(page.host.textContent).toContain('Recovered Project')
    } finally {
      await page.act(async () => page.root.unmount())
      page.host.remove()
    }
  })
})
