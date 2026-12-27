import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { InspirationCatalog, InspirationPorts } from '../../model/inspirations'

const win = new Window({ url: 'http://localhost/?lang=zh-CN' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLDivElement = win.HTMLDivElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.DocumentFragment = win.DocumentFragment
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.CustomEvent = win.CustomEvent
scope.EventTarget = win.EventTarget
scope.FocusEvent = win.FocusEvent
scope.PointerEvent = win.PointerEvent ?? win.MouseEvent
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.SVGElement = win.SVGElement
scope.NodeFilter = win.NodeFilter
scope.MutationObserver = win.MutationObserver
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

const SAMPLE_CATALOG: InspirationCatalog = {
  version: 1,
  generatedAt: '2026-12-25T00:00:00.000Z',
  sources: [
    {
      id: 'seedance',
      name: 'awesome-seedance',
      repository: 'https://github.com/LearnPrompt/awesome-seedance',
      license: 'CC BY 4.0',
    },
  ],
  items: [
    {
      id: 'v1',
      sourceId: 'seedance',
      category: 'video',
      title: '霓虹雨夜追逐',
      summary: '高速手持跟拍镜头',
      prompt: '雨夜霓虹街道，低机位手持跟拍',
      author: 'tester',
      sourceUrl: 'https://github.com/LearnPrompt/awesome-seedance',
      tags: ['夜景'],
    },
    {
      id: 't1',
      sourceId: 'seedance',
      category: 'text',
      title: '短剧分镜脚本',
      summary: '三幕反转冲突结构',
      prompt: '写一段 60 秒都市悬疑短剧脚本',
      author: 'tester',
      sourceUrl: 'https://github.com/LearnPrompt/awesome-seedance',
      tags: ['脚本'],
    },
  ],
}

describe('HomePage 灵感大厅切换与交互', () => {
  test('默认展示灵感大厅并加载目录，支持收藏/筛选/一键填入输入框与切换最近画布', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { HomePage } = await import('../home-page')
    await initI18n()
    await changeLocale('zh-CN')

    let loadCalls = 0
    let savedFavorites: string[] = []
    const notices: string[] = []

    const ports: InspirationPorts = {
      loadCatalog: async () => {
        loadCalls += 1
        if (loadCalls === 2) throw new Error('cases.json · HTTP 503')
        return SAMPLE_CATALOG
      },
      readFavorites: () => savedFavorites,
      writeFavorites: (ids) => {
        savedFavorites = [...ids]
      },
    }

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    try {
      await act(async () => {
        root.render(
          createElement(
            MemoryRouter,
            null,
            createElement(HomePage, {
              inspirations: ports,
              onNotify: (notice) => notices.push(notice.title),
            }),
          ),
        )
      })
      await act(async () => {
        await new Promise<void>((resolve) => setTimeout(resolve, 0))
      })

      expect(loadCalls).toBe(1)
      expect(host.querySelectorAll('[data-inspiration-card]').length).toBe(2)

      const refresh = Array.from(host.querySelectorAll('[data-inspiration-gallery] button')).find(
        (el) => el.textContent?.trim() === '刷新',
      ) as { click: () => void } | undefined
      await act(async () => { refresh?.click() })
      expect(host.querySelector('[data-inspiration-error]')?.textContent).toContain('cases.json · HTTP 503')
      expect(host.querySelector('[data-inspiration-card]')).toBeNull()
      const retry = host.querySelector('[data-inspiration-error] button') as { click: () => void } | null
      await act(async () => { retry?.click() })
      expect(loadCalls).toBe(3)
      expect(host.querySelector('[data-inspiration-error]')).toBeNull()
      expect(host.querySelectorAll('[data-inspiration-card]').length).toBe(2)

      // 收藏第一张卡片
      const favBtn = host.querySelector('[data-inspiration-card="v1"] button[aria-pressed]') as
        | { click: () => void }
        | null
      expect(favBtn).not.toBeNull()
      await act(async () => {
        favBtn?.click()
      })
      expect(savedFavorites).toEqual(['v1'])

      // 切到「已收藏」分类只剩 1 张
      const favTab = Array.from(host.querySelectorAll('[role="tab"]')).find((el) =>
        el.textContent?.includes('已收藏'),
      ) as { click: () => void } | undefined
      expect(favTab).toBeDefined()
      await act(async () => {
        favTab?.click()
      })
      expect(host.querySelectorAll('[data-inspiration-card]').length).toBe(1)
      expect(host.querySelector('[data-inspiration-card="v1"]')).not.toBeNull()

      // 一键填入输入框
      const useBtn = host.querySelector(
        '[data-inspiration-card="v1"] button[aria-label="填入输入框"]',
      ) as { click: () => void } | null
      expect(useBtn).not.toBeNull()
      await act(async () => {
        useBtn?.click()
      })
      const textarea = host.querySelector('textarea')
      expect(textarea?.value).toBe('雨夜霓虹街道，低机位手持跟拍')
      expect(notices.length).toBe(1)
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })
})
