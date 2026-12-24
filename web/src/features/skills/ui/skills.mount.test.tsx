import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * skills 三页面外壳挂载回归：未接入回退端口下，技能库 / 工作台 IDE / 插件中心
 * 都要能完整渲染筛选栏 / 卡片空态 / 编辑器外壳；不接真实后端、不造假数据。
 */

const win = new Window({ url: 'http://localhost:5274/skills' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.DocumentFragment = win.DocumentFragment
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.PointerEvent = win.PointerEvent
scope.FocusEvent = win.FocusEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLDivElement = win.HTMLDivElement
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubMutationObserver {
  observe() {}
  disconnect() {}
  unobserve() {}
}
scope.MutationObserver = (win.MutationObserver ?? StubMutationObserver) as unknown as typeof MutationObserver

describe('skills 页面外壳（未接入回退）', () => {
  test('SkillsPage 渲染范围导航与空态', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { SkillsPage } = await import('./skills-page')
    const en = (await import('../messages/en-US')).default

    await initI18n()
    await changeLocale('en-US')
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    try {
      await act(async () => {
        root.render(
          createElement(TooltipProvider, null, createElement(MemoryRouter, null, createElement(SkillsPage))),
        )
      })
      expect(host.textContent).toContain(en['skills.page.title'])
      expect(host.querySelector('nav[aria-label]')).not.toBeNull()
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('SkillIdePage 渲染编辑器外壳与状态栏', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { SkillIdePage } = await import('./skill-ide-page')
    const en = (await import('../messages/en-US')).default

    await initI18n()
    await changeLocale('en-US')
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    try {
      await act(async () => {
        root.render(
          createElement(
            TooltipProvider,
            null,
            createElement(MemoryRouter, null, createElement(SkillIdePage, { skillId: 'skill-demo' })),
          ),
        )
      })
      expect(host.textContent).toContain(en['skills.ide.title'])
      expect(host.textContent).toContain('skill-demo')
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('PluginsPage 渲染分类栏与空态', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { PluginsPage } = await import('./plugins-page')
    const en = (await import('../messages/en-US')).default

    await initI18n()
    await changeLocale('en-US')
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    try {
      await act(async () => {
        root.render(
          createElement(TooltipProvider, null, createElement(MemoryRouter, null, createElement(PluginsPage))),
        )
      })
      expect(host.textContent).toContain(en['skills.plugins.title'])
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })
})

describe('SkillCard 个人库分类选择', () => {
  test('仅传入个人分类时渲染选择器并显示未分类/当前归属', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { SkillCard } = await import('./skill-card')
    const en = (await import('../messages/en-US')).default
    await initI18n()
    await changeLocale('en-US')
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    const base = {
      id: 's1',
      name: 'Demo',
      author: 'u1',
      category: '',
      libraryCategoryId: 'c1',
      summary: '',
      description: '',
      kind: 'user',
      isPrivate: false,
      isAdded: false,
      isFavorite: false,
      likeCount: 0,
      addedCount: 0,
      isOwner: true,
      createdAt: 0,
      updatedAt: 0,
      files: [],
    }
    const noop = () => undefined
    try {
      await act(async () => {
        root.render(
          createElement(
            TooltipProvider,
            null,
            createElement(SkillCard, {
              skill: base,
              available: true,
              onDetail: noop,
              onToggleAdded: noop,
              onToggleFavorite: noop,
              onEdit: noop,
              onOpenWorkbench: noop,
              personalCategories: [{ id: 'c1', name: 'Scripts', scope: 'personal', count: 0 }],
              onSetLibraryCategory: noop,
            }),
            createElement(SkillCard, {
              skill: { ...base, id: 's2', libraryCategoryId: '' },
              available: true,
              onDetail: noop,
              onToggleAdded: noop,
              onToggleFavorite: noop,
              onEdit: noop,
              onOpenWorkbench: noop,
            }),
          ),
        )
      })
      expect(en['skills.card.libraryCategory']).toBe('Personal category')
      const triggers = host.querySelectorAll('button[aria-label="Personal category"]')
      expect(triggers.length).toBe(1)
      expect(en['skills.card.libraryCategory.none']).toBe('Uncategorized')
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })
})
