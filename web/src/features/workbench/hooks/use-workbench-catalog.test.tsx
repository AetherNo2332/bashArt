import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { WorkbenchCatalogPort } from '../model/ports'
import type { useWorkbenchCatalog } from './use-workbench-catalog'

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
let useCatalog: typeof useWorkbenchCatalog

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useWorkbenchCatalog: useCatalog } = await import('./use-workbench-catalog'))
})

const catalog: WorkbenchCatalogPort = {
  listCategories: async () => [{ id: 'c1', title: 'Studio' }],
  listScenes: async () => [
    { id: 's1', title: 'Studio', categoryId: 'c1', description: 'clean backdrop' },
  ],
  listModels: async () => [{ id: 'm1', label: 'Model', kind: 'image' }],
  listSpecs: async () => [{ id: 'sp1', label: 'Spec', kind: 'image' }],
  listPresets: async () => [{ id: 'p1', title: 'Preset', category: 'background' }],
}

interface Harness {
  api: ReturnType<typeof useCatalog>
  dispose: () => void
}

async function flush(): Promise<void> {
  await act(async () => {
    await new Promise<void>((resolve) => setTimeout(resolve, 0))
  })
}

function mount(ports: { catalog?: WorkbenchCatalogPort }): Harness {
  let api: ReturnType<typeof useCatalog> | null = null
  function Probe() {
    api = useCatalog(ports, 'image')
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
      return api as ReturnType<typeof useCatalog>
    },
    dispose() {
      act(() => root.unmount())
      host.remove()
    },
  }
}

describe('useWorkbenchCatalog 目录轴未接入', () => {
  test('各列表为空，available=false，不造假数据', () => {
    const h = mount({})
    try {
      expect(h.api.available).toBe(false)
      expect(h.api.categories).toEqual([])
      expect(h.api.scenes).toEqual([])
      expect(h.api.models).toEqual([])
      expect(h.api.specs).toEqual([])
      expect(h.api.presets).toEqual([])
    } finally {
      h.dispose()
    }
  })
})

describe('useWorkbenchCatalog 目录轴已接入', () => {
  test('返回分类 / 场景 / 模型 / 规格 / 预设列表', async () => {
    const h = mount({ catalog })
    try {
      await flush()
      expect(h.api.available).toBe(true)
      expect(h.api.categories).toHaveLength(1)
      expect(h.api.scenes).toHaveLength(1)
      expect(h.api.models).toHaveLength(1)
      expect(h.api.specs).toHaveLength(1)
      expect(h.api.presets).toHaveLength(1)
      expect(h.api.error).toBeNull()
    } finally {
      h.dispose()
    }
  })

  test('公共模型目录成功而其他目录轴拒绝时仍载入模型，并暴露该轴错误', async () => {
    const mixedCatalog: WorkbenchCatalogPort = {
      ...catalog,
      listModels: async (kind) =>
        kind === 'image' ? [{ id: 'flux-image', label: 'Flux Image', kind: 'image' }] : [],
      listPresets: async () => {
        throw new Error('presets endpoint denied')
      },
    }
    const h = mount({ catalog: mixedCatalog })
    try {
      await flush()
      expect(h.api.available).toBe(true)
      expect(h.api.models).toEqual([{ id: 'flux-image', label: 'Flux Image', kind: 'image' }])
      expect(h.api.presets).toEqual([])
      expect(h.api.categories).toHaveLength(1)
      expect(h.api.scenes).toHaveLength(1)
      expect(h.api.specs).toHaveLength(1)
      expect(h.api.error).toBe('presets endpoint denied')
      expect(h.api.loading).toBe(false)
    } finally {
      h.dispose()
    }
  })
})
