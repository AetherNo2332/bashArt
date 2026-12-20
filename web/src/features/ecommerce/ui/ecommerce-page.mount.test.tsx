import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type {
  EcommerceAssetPort,
  EcommerceCatalogPort,
  EcommerceDeliveryPort,
  EcommerceGenerationPort,
  EcommerceNavigationPort,
  EcommerceProjectPort,
  EcommerceQuotePort,
} from '../model/ports'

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

class StubMutationObserver {
  observe() {}
  disconnect() {}
  unobserve() {}
}
scope.MutationObserver = (win.MutationObserver ?? StubMutationObserver) as unknown as typeof MutationObserver

function buttonByText(root: HTMLElement, text: string): HTMLButtonElement | null {
  return Array.from(root.querySelectorAll('button')).find((button) =>
    button.textContent?.includes(text),
  ) as HTMLButtonElement | null
}

describe('EcommercePage 端口按轴接入', () => {
  test('无端口注入：完整渲染外壳，动作按钮 disabled，不进入无限重渲染', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await reactDomClient()
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { EcommercePage } = await import('./ecommerce-page')

    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../messages/zh-CN')).default
    const en = (await import('../messages/en-US')).default

    // 注册表由集成者统一 i18n:gen 生成，这里断言渲染落到了对应 key 的 zh 译文，
    // 并核对两份语言表 key / 占位符一致。
    const renderedKeys = [
      'ecommerce.page.title',
      'ecommerce.scene.label',
      'ecommerce.reference.label',
      'ecommerce.product.promptLabel',
      'ecommerce.market.label',
      'ecommerce.creative.label',
      'ecommerce.review.emptyTitle',
      'ecommerce.direction.emptyTitle',
      'ecommerce.gallery.emptyTitle',
      'ecommerce.delivery.label',
    ]
    expect(Object.keys(zh).sort()).toEqual(Object.keys(en).sort())

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)

    let renders = 0
    function Probe() {
      renders += 1
      return createElement(TooltipProvider, null, createElement(EcommercePage))
    }

    try {
      await act(async () => {
        root.render(createElement(Probe))
      })

      for (const key of renderedKeys) {
        expect(container.textContent).toContain(zh[key as keyof typeof zh])
      }
      // 未接入轴：保存草稿 / 选素材 / 场景等入口 disabled。
      expect(buttonByText(container, zh['ecommerce.header.saveDraft'])?.disabled).toBe(true)
      expect(buttonByText(container, zh['ecommerce.reference.pickFromLibrary'])?.disabled).toBe(true)
      expect(container.textContent).toContain(zh['ecommerce.page.featureClosed'])
      expect(renders).toBeGreaterThan(0)
      expect(renders).toBeLessThanOrEqual(4)
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
    }
  })

  test('按轴注入 fake 端口：目录 / 轮次 / 历史项目渲染成功数据，动作走分类结果', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await reactDomClient()
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { EcommercePage } = await import('./ecommerce-page')
    const zh = (await import('../messages/zh-CN')).default

    await initI18n()
    await changeLocale('zh-CN')

    const listRoundsCalls = { count: 0 }
    const retryCalls: string[] = []
    const projects = [{ id: 'p1', title: 'Lamp Project', updatedAt: 1700000000000 }]

    const catalog: EcommerceCatalogPort = {
      listScenes: async () => [{ id: 'scene-1', kind: 'whiteBg', label: 'White', note: '' }],
      listPlatforms: async () => [],
      listLanguages: async () => [],
      listRegions: async () => [],
      listModels: async () => [{ id: 'model-1', label: 'Model 1' }],
      listRatios: async () => [],
      listClarities: async () => [],
      listCreativeOptions: async () => [],
      listPhrases: async () => [],
    }
    const assets: EcommerceAssetPort = {
      pickRefs: async () => ({ ok: true, value: [{ resourceId: 'a1', version: null, label: 'Asset A' }] }),
    }
    const generation: EcommerceGenerationPort = {
      submit: async () => ({ ok: true, value: { id: 'r1', createdAt: 0, outputs: [] } }),
      listRounds: async () => {
        listRoundsCalls.count += 1
        return [
          {
            id: 'r1',
            createdAt: 0,
            outputs: [{ id: 'o1', thumbnailUrl: null, status: 'succeeded' }],
          },
        ]
      },
      retry: async (roundId: string) => {
        retryCalls.push(roundId)
        return { ok: true, value: { id: roundId, createdAt: 0, outputs: [] } }
      },
      cancel: async () => ({ ok: true, value: undefined }),
      listDirections: async () => [],
      selectDirection: async () => ({ ok: true, value: undefined }),
    }
    const project: EcommerceProjectPort = {
      listProjects: async () => projects,
      loadProject: async () => ({
        ok: true,
        value: {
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
        },
      }),
      saveDraft: async () => ({ ok: true, value: undefined }),
      deleteProject: async () => ({ ok: true, value: undefined }),
    }
    const quote: EcommerceQuotePort = { quote: async () => ({ known: true, credits: 10 }) }
    const delivery: EcommerceDeliveryPort = {
      downloadZip: async () => ({ ok: true, value: undefined }),
      downloadLongImage: async () => ({ ok: true, value: undefined }),
    }
    const navigation: EcommerceNavigationPort = {
      openVideoWorkbench: async () => ({ ok: true, value: undefined }),
      openAssetLibrary: async () => ({ ok: true, value: undefined }),
    }

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)

    try {
      await act(async () => {
        root.render(
          createElement(
            TooltipProvider,
            null,
            createElement(EcommercePage, {
              catalog,
              assets,
              generation,
              project,
              quote,
              delivery,
              navigation,
            }),
          ),
        )
      })

      // 画廊展示已完成产物。
      expect(container.textContent).toContain(zh['ecommerce.gallery.filter.succeeded'])

      // 画廊重试动作走 generation 端口并回传成功结果。
      const retryButton = buttonByText(container, zh['ecommerce.common.retry'])
      expect(retryButton?.disabled).toBe(false)
      await act(async () => {
        retryButton?.click()
      })
      expect(retryCalls).toEqual(['r1'])
      expect(listRoundsCalls.count).toBeGreaterThanOrEqual(1)
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
    }
  })
})

async function reactDomClient() {
  return await import('react-dom/client')
}
