import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { DramaModelCatalogPort, DramaProjectCommandPort, DramaQuotePort } from '../model/ports'
import type { useDramaDraft } from './use-drama-draft'
const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
Object.assign(scope, {
  window: win,
  document: win.document,
  navigator: win.navigator,
  HTMLElement: win.HTMLElement,
  HTMLDivElement: win.HTMLDivElement,
  Element: win.Element,
  Node: win.Node,
  Event: win.Event,
  IS_REACT_ACT_ENVIRONMENT: true,
})
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
type ReactModule = typeof import('react')
let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: (typeof import('react-dom/client'))['createRoot']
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
  return { listModels: async () => [] }
}
function fakeQuote(): DramaQuotePort {
  return {
    estimateQuote: async () => ({
      known: false,
      episodeCount: null,
      creditsMin: null,
      creditsMax: null,
    }),
  }
}
function fakeCommand(over?: Partial<DramaProjectCommandPort>): DramaProjectCommandPort {
  return { createProject: async () => ({ ok: true, projectId: 'p1' }), ...over }
}
function mount(
  modelCatalog?: DramaModelCatalogPort,
  quote?: DramaQuotePort,
  projectCommand?: DramaProjectCommandPort,
) {
  let api: ReturnType<typeof useDraft> | null = null
  function Probe() {
    api = useDraft(modelCatalog, quote, projectCommand)
    return createElement('div')
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  act(() => root.render(createElement(Probe)))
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
  test('缺省命令轴返回 unavailable，报价不阻塞纯表单准入', async () => {
    const h = mount()
    try {
      expect(h.api.commandAvailable).toBe(false)
      expect(h.api.canCreate).toBe(false)
      const result = await h.api.submit()
      expect(result.ok).toBe(false)
      if (!result.ok) expect(result.reason).toBe('unavailable')
    } finally {
      h.dispose()
    }
  })
  test('命令轴成功提交真实创建结果', async () => {
    const h = mount(fakeCatalog(), fakeQuote(), fakeCommand())
    try {
      act(() => h.api.setDraft({ title: 'Demo', sourceText: 'Body' }))
      await act(async () => {})
      expect(h.api.canCreate).toBe(true)
      await expect(h.api.submit()).resolves.toEqual({ ok: true, projectId: 'p1' })
    } finally {
      h.dispose()
    }
  })
  test('命令轴抛错归类为 unknown', async () => {
    const h = mount(
      undefined,
      undefined,
      fakeCommand({
        createProject: async () => {
          throw new Error('boom')
        },
      }),
    )
    try {
      act(() => h.api.setDraft({ title: 'Demo', sourceText: 'Body' }))
      const result = await h.api.submit()
      expect(result).toEqual({ ok: false, reason: 'unknown' })
    } finally {
      h.dispose()
    }
  })
})

test('invalid splits never submit and partial success preserves the recovery id without quote', async () => {
  let calls = 0
  const h = mount(undefined, undefined, {
    createProject: async () => {
      calls++
      return { ok: false, reason: 'conflict', projectId: 'saved' }
    },
  })
  try {
    for (const value of [0, 1.5, 13]) {
      act(() => h.api.setDraft({ title: 'Demo', sourceText: 'Body', chaptersPerEpisode: value }))
      expect(h.api.canCreate).toBe(false)
      expect(await h.api.submit()).toEqual({ ok: false, reason: 'validation' })
    }
    expect(calls).toBe(0)
    act(() => h.api.setDraft({ chaptersPerEpisode: 1 }))
    expect(h.api.canCreate).toBe(true)
    expect(await h.api.submit()).toEqual({ ok: false, reason: 'conflict', projectId: 'saved' })
    expect(calls).toBe(1)
  } finally {
    h.dispose()
  }
})
