import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { DramaProjectReadPort } from '../model/ports'
import type { DramaProject } from '../model/types'
import { useDramaList, type DramaListApi } from './use-drama-list'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLDivElement = win.HTMLDivElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

type ReactModule = typeof import('react')
let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: (typeof import('react-dom/client'))['createRoot']

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  await import('@/i18n').then((module) => module.initI18n())
})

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

interface Harness {
  api: DramaListApi
  dispose: () => void
}

function mount(read?: DramaProjectReadPort): Harness {
  let api: DramaListApi | null = null
  function Probe() {
    api = useDramaList(read)
    return createElement('div')
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  act(() =>
    root.render(
      createElement(QueryClientProvider, { client: new QueryClient() }, createElement(Probe)),
    ),
  )
  return {
    get api() {
      return api as DramaListApi
    },
    dispose() {
      act(() => root.unmount())
      host.remove()
    },
  }
}

describe('useDramaList 加载 / 错误 / 陈旧态', () => {
  test('首次加载 pending：loading=true、列表为空、无错误；成功后落库并清除加载态', async () => {
    const fx = fakeRead()
    const h = mount(fx.port)
    try {
      expect(h.api.loading).toBe(true)
      expect(h.api.projects).toEqual([])
      expect(h.api.error).toBeNull()
      expect(h.api.stale).toBe(false)

      await act(async () => {
        fx.pending[0]!.resolve([project('p1', 'Demo')])
        await Bun.sleep(10)
      })
      expect(h.api.loading).toBe(false)
      expect(h.api.projects).toHaveLength(1)
      expect(h.api.error).toBeNull()
      expect(h.api.stale).toBe(false)
    } finally {
      h.dispose()
    }
  })

  test('首次失败：写入 error、stale=false；重试成功后恢复', async () => {
    const fx = fakeRead()
    const h = mount(fx.port)
    try {
      await act(async () => {
        fx.pending[0]!.reject(new Error('boom'))
        await Bun.sleep(10)
      })
      expect(h.api.error).toBe('boom')
      expect(h.api.stale).toBe(false)
      expect(h.api.projects).toEqual([])

      await act(async () => {
        h.api.reload()
        await Bun.sleep(10)
      })
      expect(h.api.loading).toBe(true)
      await act(async () => {
        fx.pending[1]!.resolve([project('p2', 'Demo 2')])
        await Bun.sleep(10)
      })
      expect(h.api.error).toBeNull()
      expect(h.api.stale).toBe(false)
      expect(h.api.projects).toHaveLength(1)
    } finally {
      h.dispose()
    }
  })

  test('刷新失败：保留旧数据并置 stale；再次刷新成功后清除', async () => {
    const fx = fakeRead()
    const h = mount(fx.port)
    try {
      await act(async () => {
        fx.pending[0]!.resolve([project('p1', 'A'), project('p2', 'B')])
        await Bun.sleep(10)
      })
      expect(h.api.projects).toHaveLength(2)

      await act(async () => {
        h.api.reload()
        await Bun.sleep(10)
      })
      await act(async () => {
        fx.pending[1]!.reject(new Error('boom'))
        await Bun.sleep(10)
      })
      expect(h.api.projects).toHaveLength(2)
      expect(h.api.error).toBe('boom')
      expect(h.api.stale).toBe(true)

      await act(async () => {
        h.api.reload()
        await Bun.sleep(10)
      })
      await act(async () => {
        fx.pending[2]!.resolve([project('p3', 'C')])
        await Bun.sleep(10)
      })
      expect(h.api.projects).toHaveLength(1)
      expect(h.api.error).toBeNull()
      expect(h.api.stale).toBe(false)
    } finally {
      h.dispose()
    }
  })

  test('读轴未接入：loading 保持 false，不发起请求、不写错误', () => {
    const h = mount()
    try {
      expect(h.api.readAvailable).toBe(false)
      expect(h.api.loading).toBe(false)
      expect(h.api.error).toBeNull()
      expect(h.api.stale).toBe(false)
      expect(h.api.projects).toEqual([])
    } finally {
      h.dispose()
    }
  })
})
