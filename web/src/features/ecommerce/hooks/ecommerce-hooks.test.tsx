import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type {
  EcommerceGenerationPort,
  EcommerceProjectPort,
} from '../model/ports'
import type { EcommerceDraft } from '../model/types'
import type { EcommerceCatalogApi } from './use-ecommerce-catalog'
import type { EcommerceDraftApi } from './use-ecommerce-draft'
import type { EcommerceHistoryApi } from './use-ecommerce-history'
import type { EcommerceRoundsApi } from './use-ecommerce-rounds'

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

let useEcommerceCatalog: typeof import('./use-ecommerce-catalog')['useEcommerceCatalog']
let useEcommerceDraft: typeof import('./use-ecommerce-draft')['useEcommerceDraft']
let useEcommerceHistory: typeof import('./use-ecommerce-history')['useEcommerceHistory']
let useEcommerceRounds: typeof import('./use-ecommerce-rounds')['useEcommerceRounds']

const emptyDraft = (): EcommerceDraft => ({
  sceneId: null,
  references: [],
  referenceMethod: 'product',
  productName: '',
  phrases: [],
  prompt: '',
  platformIds: [],
  languageId: null,
  regionIds: [],
  modelId: null,
  ratioId: null,
  clarityId: null,
  count: 1,
  modelPhotos: false,
  creative: { tone: null, fontStyle: null, colorRhythm: null, infoDensity: null, layout: null },
})

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useEcommerceCatalog } = await import('./use-ecommerce-catalog'))
  ;({ useEcommerceDraft } = await import('./use-ecommerce-draft'))
  ;({ useEcommerceHistory } = await import('./use-ecommerce-history'))
  ;({ useEcommerceRounds } = await import('./use-ecommerce-rounds'))
})

interface Harness<TApi> {
  api: TApi
  dispose: () => void
}

function mount<TApi>(render: () => TApi): Harness<TApi> {
  let api: TApi | null = null
  function Probe() {
    api = render()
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
      return api as TApi
    },
    dispose() {
      act(() => root.unmount())
      host.remove()
    },
  }
}

describe('useEcommerceRounds 结果契约', () => {
  test('端口缺省：全部动作返回 unavailable 分类失败', async () => {
    const h = mount<EcommerceRoundsApi>(() => useEcommerceRounds())
    try {
      const [retry, cancel, zip, longImage, video, asset] = await Promise.all([
        h.api.retry('r1'),
        h.api.cancel('r1'),
        h.api.downloadZip('r1'),
        h.api.downloadLongImage('r1'),
        h.api.openVideoWorkbench('r1'),
        h.api.openAssetLibrary(),
      ])
      expect(retry).toEqual({ ok: false, failure: { reason: 'unavailable' } })
      expect(cancel).toEqual({ ok: false, failure: { reason: 'unavailable' } })
      expect(zip).toEqual({ ok: false, failure: { reason: 'unavailable' } })
      expect(longImage).toEqual({ ok: false, failure: { reason: 'unavailable' } })
      expect(video).toEqual({ ok: false, failure: { reason: 'unavailable' } })
      expect(asset).toEqual({ ok: false, failure: { reason: 'unavailable' } })
      expect(h.api.generationUnavailable).toBe(true)
      expect(h.api.deliveryUnavailable).toBe(true)
      expect(h.api.navigationUnavailable).toBe(true)
    } finally {
      h.dispose()
    }
  })

  test('生成轴 fake：重试成功回传值；取消抛错归类 unknown；交付 / 导航缺省仍 unavailable', async () => {
    const generation: EcommerceGenerationPort = {
      submit: async () => ({ ok: true, value: { id: 'r1', createdAt: 0, outputs: [] } }),
      listRounds: async () => [],
      retry: async (roundId: string) => ({ ok: true, value: { id: roundId, createdAt: 0, outputs: [] } }),
      cancel: async () => {
        throw new Error('boom')
      },
      listDirections: async () => [],
      selectDirection: async () => ({ ok: true, value: undefined }),
    }
    const h = mount<EcommerceRoundsApi>(() => useEcommerceRounds(generation))
    try {
      const retry = await h.api.retry('r1')
      expect(retry.ok).toBe(true)
      if (retry.ok) expect(retry.value.id).toBe('r1')

      const cancel = await h.api.cancel('r1')
      expect(cancel).toEqual({ ok: false, failure: { reason: 'unknown', message: 'boom' } })

      const zip = await h.api.downloadZip('r1')
      expect(zip).toEqual({ ok: false, failure: { reason: 'unavailable' } })
      const video = await h.api.openVideoWorkbench('r1')
      expect(video).toEqual({ ok: false, failure: { reason: 'unavailable' } })
      expect(h.api.generationUnavailable).toBe(false)
      expect(h.api.deliveryUnavailable).toBe(true)
      expect(h.api.navigationUnavailable).toBe(true)
    } finally {
      h.dispose()
    }
  })
})

describe('useEcommerceHistory 结果契约', () => {
  test('项目轴缺省：载入 / 删除返回 unavailable', async () => {
    const h = mount<EcommerceHistoryApi>(() => useEcommerceHistory())
    try {
      const load = await h.api.load('p1')
      const remove = await h.api.remove('p1')
      expect(load).toEqual({ ok: false, failure: { reason: 'unavailable' } })
      expect(remove).toEqual({ ok: false, failure: { reason: 'unavailable' } })
      expect(h.api.unavailable).toBe(true)
    } finally {
      h.dispose()
    }
  })

  test('项目轴 fake：载入回传草稿；删除成功后刷新列表', async () => {
    let listCalls = 0
    const project: EcommerceProjectPort = {
      listProjects: async () => {
        listCalls += 1
        return [{ id: 'p1', title: 'Lamp', updatedAt: 1 }]
      },
      loadProject: async () => ({ ok: true, value: emptyDraft() }),
      saveDraft: async () => ({ ok: true, value: undefined }),
      deleteProject: async () => ({ ok: true, value: undefined }),
    }
    const h = mount<EcommerceHistoryApi>(() => useEcommerceHistory(project))
    try {
      await act(async () => undefined)
      const load = await h.api.load('p1')
      expect(load.ok).toBe(true)
      const remove = await h.api.remove('p1')
      expect(remove.ok).toBe(true)
      expect(listCalls).toBeGreaterThanOrEqual(2)
      expect(h.api.unavailable).toBe(false)
    } finally {
      h.dispose()
    }
  })
})

describe('useEcommerceDraft / useEcommerceCatalog 缺省态', () => {
  test('报价轴缺省：报价未知；目录轴缺省：不可用且列表为空', async () => {
    const draftH = mount<EcommerceDraftApi>(() => useEcommerceDraft())
    try {
      await act(async () => undefined)
      expect(draftH.api.quote.known).toBe(false)
    } finally {
      draftH.dispose()
    }

    const catalogH = mount<EcommerceCatalogApi>(() => useEcommerceCatalog())
    try {
      expect(catalogH.api.unavailable).toBe(true)
      expect(catalogH.api.scenes).toEqual([])
      expect(catalogH.api.models).toEqual([])
    } finally {
      catalogH.dispose()
    }
  })

  test('报价轴 fake：回传已知报价', async () => {
    const quotePort = { quote: async () => ({ known: true, credits: 12 }) }
    const h = mount<EcommerceDraftApi>(() => useEcommerceDraft(quotePort))
    try {
      await act(async () => undefined)
      expect(h.api.quote.credits).toBe(12)
    } finally {
      h.dispose()
    }
  })
})
