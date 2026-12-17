import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { WorkbenchPorts } from '../model/ports'
import type { WorkbenchQuote } from '../model/types'
import type { useWorkbenchDraft } from './use-workbench-draft'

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
let useDraft: typeof useWorkbenchDraft

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useWorkbenchDraft: useDraft } = await import('./use-workbench-draft'))
  await import('@/i18n').then((module) => module.initI18n())
})

function makePorts(quote: WorkbenchQuote): WorkbenchPorts {
  return {
    available: true,
    accountScope: 'test',
    catalog: {
      listCategories: async () => [],
      listScenes: async () => [],
      listModels: async () => [],
      listSpecs: async () => [],
      listPresets: async () => [],
    },
    assets: { pickRefs: async () => [] },
    generation: {
      submit: async () => {
        throw new Error('not connected')
      },
      listBatches: async () => [],
      retry: async () => {
        throw new Error('not connected')
      },
      cancel: async () => undefined,
      downloadOutput: async () => undefined,
      useAsReference: async () => ({ resourceId: 'ref-1', version: null, label: 'Reference' }),
      makeVideo: async () => undefined,
    },
    quote: { quote: async () => quote },
  }
}

interface Harness {
  api: ReturnType<typeof useDraft>
  dispose: () => void
}

function mount(ports: WorkbenchPorts): Harness {
  let api: ReturnType<typeof useDraft> | null = null
  function Probe() {
    api = useDraft(ports, 'image')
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

describe('useWorkbenchDraft', () => {
  test('初始缺提示词 / 模型 / 规格，报价未知时不可提交', () => {
    const h = mount(makePorts({ known: false, credits: null }))
    try {
      expect(h.api.issues).toContain('promptEmpty')
      expect(h.api.issues).toContain('modelMissing')
      expect(h.api.issues).toContain('specMissing')
      expect(h.api.canSubmit).toBe(false)
    } finally {
      h.dispose()
    }
  })

  test('表单齐备且报价已知时可提交', async () => {
    const h = mount(makePorts({ known: true, credits: 12 }))
    try {
      act(() => {
        h.api.setPrompt('a calm studio scene')
        h.api.setModel('model-1')
        h.api.setSpec('spec-1')
      })
      await act(async () => {
        //  flush 报价 effect
      })
      expect(h.api.issues).toEqual([])
      expect(h.api.canSubmit).toBe(true)
      expect(h.api.quote.credits).toBe(12)
    } finally {
      h.dispose()
    }
  })
})
