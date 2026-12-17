import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type {
  DramaModelCatalogPort,
  DramaProjectCommandPort,
  DramaQuotePort,
} from '../model/ports'
import type { useDramaDraft } from './use-drama-draft'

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
let createRoot: typeof import('react-dom/client')['createRoot']
let useDraft: typeof useDramaDraft

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useDramaDraft: useDraft } = await import('./use-drama-draft'))
  await import('@/i18n').then((module) => module.initI18n())
})

function fakeCatalog(): DramaModelCatalogPort {
  return { listModels: async () => [{ id: 'm1', label: 'Model 1' }] }
}

function fakeQuote(): DramaQuotePort {
  return {
    estimateQuote: async () => ({ known: true, episodeCount: 3, creditsMin: 10, creditsMax: 20 }),
  }
}

function fakeCommand(over?: Partial<DramaProjectCommandPort>): DramaProjectCommandPort {
  return {
    createProject: async () => ({ ok: true, projectId: 'p1' }),
    saveDraft: async () => ({ ok: true }),
    deleteProject: async () => ({ ok: true }),
    ...over,
  }
}

interface Harness {
  api: ReturnType<typeof useDraft>
  dispose: () => void
}

function mount(
  modelCatalog?: DramaModelCatalogPort,
  quote?: DramaQuotePort,
  projectCommand?: DramaProjectCommandPort,
): Harness {
  let api: ReturnType<typeof useDraft> | null = null
  function Probe() {
    api = useDraft(modelCatalog, quote, projectCommand)
    return createElement('div')
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  act(() => {
    root.render(createElement(Probe))
  })
  return {
    get api() {
      return api as ReturnType<typeof useDraft>
    },
    dispose() {
      act(() => root.unmount())
      host.remove()
    },
  }
}

describe('useDramaDraft 端口轴契约', () => {
  test('缺省各轴：模型为空、报价未知、命令不可用，写动作返回 unavailable', async () => {
    const h = mount()
    try {
      expect(h.api.modelsAvailable).toBe(false)
      expect(h.api.quoteAvailable).toBe(false)
      expect(h.api.commandAvailable).toBe(false)
      expect(h.api.models).toEqual([])
      expect(h.api.quote.known).toBe(false)
      expect(h.api.canCreate).toBe(false)

      const submitted = await h.api.submit()
      expect(submitted.ok).toBe(false)
      if (!submitted.ok) expect(submitted.reason).toBe('unavailable')

      const saved = await h.api.saveDraft()
      expect(saved.ok).toBe(false)
      if (!saved.ok) expect(saved.reason).toBe('unavailable')
    } finally {
      h.dispose()
    }
  })

  test('命令轴成功：表单齐备且报价已知时提交返回 projectId，存草稿成功', async () => {
    const h = mount(fakeCatalog(), fakeQuote(), fakeCommand())
    try {
      act(() => {
        h.api.setDraft({ title: 'Demo', sourceText: 'Body' })
        h.api.setModel('m1')
      })
      await act(async () => {
        // flush 报价 effect
      })
      expect(h.api.canCreate).toBe(true)

      const submitted = await h.api.submit()
      expect(submitted.ok).toBe(true)
      if (submitted.ok) expect(submitted.projectId).toBe('p1')

      const saved = await h.api.saveDraft()
      expect(saved.ok).toBe(true)
    } finally {
      h.dispose()
    }
  })

  test('命令轴抛错：失败 reason 归为 unknown，不吞成 boolean / null', async () => {
    const failing = fakeCommand({
      createProject: async () => {
        throw new Error('boom')
      },
      saveDraft: async () => {
        throw new Error('boom')
      },
    })
    const h = mount(fakeCatalog(), fakeQuote(), failing)
    try {
      act(() => {
        h.api.setDraft({ title: 'Demo', sourceText: 'Body' })
        h.api.setModel('m1')
      })
      await act(async () => {})

      const submitted = await h.api.submit()
      expect(submitted.ok).toBe(false)
      if (!submitted.ok) expect(submitted.reason).toBe('unknown')

      const saved = await h.api.saveDraft()
      expect(saved.ok).toBe(false)
      if (!saved.ok) expect(saved.reason).toBe('unknown')
    } finally {
      h.dispose()
    }
  })
})
