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
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { DeviceProvider } = await import('@/shared/device/device-context')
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
            DeviceProvider,
            { ports: createFakeDevicePorts() },
            createElement(
              TooltipProvider,
              null,
              createElement(MemoryRouter, null, createElement(SkillIdePage, { skillId: 'skill-demo' })),
            ),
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
      status: 'draft' as const,
      isPrivate: false,
      isAdded: false,
      isFavorite: false,
      likeCount: 0,
      addedCount: 0,
      isOwner: true,
      revision: 1,
      versions: [],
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
              onDelete: noop,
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
              onDelete: noop,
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

describe('SkillCard 计数与收藏/加入交互', () => {
  const baseSkill = {
    author: 'tester',
    category: '',
    libraryCategoryId: '',
    summary: 'A reusable skill',
    description: '',
    kind: 'user',
    status: 'published' as const,
    isPrivate: false,
    isAdded: false,
    isFavorite: false,
    likeCount: 0,
    addedCount: 0,
    isOwner: false,
    revision: 1,
    versions: [],
    createdAt: 0,
    updatedAt: 0,
    files: [],
  }

  test('计数为 0 或负数时不显示假计数，收藏与加入仍可触发', async () => {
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
    const favoriteClicks: string[] = []
    const addedClicks: string[] = []
    const noop = () => undefined
    const zero = { ...baseSkill, id: 's-zero', name: 'Zero Count Skill' }
    const negative = {
      ...baseSkill,
      id: 's-negative',
      name: 'Negative Count Skill',
      likeCount: -3,
      addedCount: -1,
    }

    try {
      await act(async () => {
        root.render(
          createElement(
            TooltipProvider,
            null,
            createElement(SkillCard, {
              skill: zero,
              available: true,
              onDetail: noop,
              onToggleAdded: (skill) => addedClicks.push(skill.id),
              onToggleFavorite: (skill) => favoriteClicks.push(skill.id),
              onEdit: noop,
              onDelete: noop,
              onOpenWorkbench: noop,
            }),
            createElement(SkillCard, {
              skill: negative,
              available: true,
              onDetail: noop,
              onToggleAdded: (skill) => addedClicks.push(skill.id),
              onToggleFavorite: (skill) => favoriteClicks.push(skill.id),
              onEdit: noop,
              onDelete: noop,
              onOpenWorkbench: noop,
            }),
          ),
        )
      })

      const cards = host.querySelectorAll('article')
      expect(cards.length).toBe(2)
      for (const card of cards) {
        expect(card.textContent ?? '').not.toMatch(/[0-9]/)
      }
      const favoriteButtons = Array.from(
        host.querySelectorAll('button[aria-label="Favorite"]'),
      ) as unknown as HTMLButtonElement[]
      expect(favoriteButtons.length).toBe(2)
      for (const button of favoriteButtons) {
        expect(button.getAttribute('aria-pressed')).toBe('false')
        expect(button.textContent?.trim()).toBe('')
      }
      const addButtons = (Array.from(host.querySelectorAll('article button')) as unknown as HTMLButtonElement[]).filter(
        (button) => button.textContent?.trim() === en['skills.card.add'],
      )
      expect(addButtons.length).toBe(2)

      await act(async () => {
        favoriteButtons[0]!.click()
        favoriteButtons[1]!.click()
        addButtons[0]!.click()
        addButtons[1]!.click()
      })
      expect(favoriteClicks).toEqual(['s-zero', 's-negative'])
      expect(addedClicks).toEqual(['s-zero', 's-negative'])
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('真实正计数仍按紧凑格式显示，收藏与加入态保持可访问语义', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { SkillCard } = await import('./skill-card')
    await initI18n()
    await changeLocale('en-US')
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    const noop = () => undefined

    try {
      await act(async () => {
        root.render(
          createElement(
            TooltipProvider,
            null,
            createElement(SkillCard, {
              skill: {
                ...baseSkill,
                id: 's-positive',
                name: 'Popular Skill',
                likeCount: 1200,
                addedCount: 3400,
                isFavorite: true,
                isAdded: true,
              },
              available: true,
              onDetail: noop,
              onToggleAdded: noop,
              onToggleFavorite: noop,
              onEdit: noop,
              onDelete: noop,
              onOpenWorkbench: noop,
            }),
          ),
        )
      })

      const card = host.querySelector('article')
      expect(card).not.toBeNull()
      const favorite = card?.querySelector('button[aria-label="Favorite"]') as HTMLButtonElement | null
      expect(favorite).not.toBeNull()
      expect(favorite?.getAttribute('aria-pressed')).toBe('true')
      expect(favorite?.textContent?.trim()).toBe('1.2k')
      const addedCount = Array.from(card!.querySelectorAll('span')).find(
        (span) => span.textContent?.trim() === '3.4k',
      )
      expect(addedCount).toBeDefined()
      const addedButton = card?.querySelector('button[aria-pressed="true"]:not([aria-label])')
      expect(addedButton).not.toBeNull()
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })
})

describe('SkillCard 徽标单行布局', () => {
  test('私有 + 我的 + 草稿 三枚徽标与标题同排，不换行挤压', async () => {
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
    const noop = () => undefined

    try {
      await act(async () => {
        root.render(
          createElement(
            TooltipProvider,
            null,
            createElement(SkillCard, {
              skill: {
                id: 's-three-badges',
                name: 'A Rather Long Skill Name That Must Truncate Before The Badges',
                author: '',
                category: '',
                libraryCategoryId: '',
                summary: '',
                description: '',
                kind: 'user',
                status: 'draft' as const,
                isPrivate: true,
                isAdded: false,
                isFavorite: false,
                likeCount: 0,
                addedCount: 0,
                isOwner: true,
                revision: 1,
                versions: [],
                createdAt: 0,
                updatedAt: 0,
                files: [],
              },
              available: true,
              onDetail: noop,
              onToggleAdded: noop,
              onToggleFavorite: noop,
              onEdit: noop,
              onDelete: noop,
              onOpenWorkbench: noop,
            }),
          ),
        )
      })

      const card = host.querySelector('article')
      expect(card).not.toBeNull()
      const title = card?.querySelector('button') as HTMLButtonElement | null
      expect(title?.textContent).toContain('A Rather Long Skill Name')
      const row = title?.parentElement ?? null
      expect(row).not.toBeNull()
      // 徽标排与标题同一 flex 行：禁止换行，标题可截断收缩，徽标保持单行且不被压缩。
      const rowClass = row?.className ?? ''
      expect(rowClass).toContain('flex-nowrap')
      expect(rowClass).not.toContain('flex-wrap')
      expect(title?.className).toContain('truncate')
      expect(title?.className).toContain('min-w-0')
      const badges = Array.from(row?.querySelectorAll('span') ?? [])
      expect(badges.map((badge) => badge.textContent?.trim())).toEqual([
        en['skills.card.private'],
        en['skills.card.owner'],
        en['skills.status.draft'],
      ])
      for (const badge of badges) {
        expect(badge.parentElement).toBe(row)
        expect(badge.className).toContain('whitespace-nowrap')
        expect(badge.className).toContain('shrink-0')
      }
      // 作者行仍在标题行下方，未被徽标改到同一容器。
      expect(card?.querySelector('[data-skill-author]')?.parentElement).not.toBe(row)
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })
})

describe('SkillInstallModal ZIP 子目录提示', () => {
  test('ZIP 模式在子目录输入下显示正斜杠提示，中英文案同步', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { SkillInstallModal } = await import('./skill-install-modal')
    const { emptyInstallDraft } = await import('../model/types')
    const en = (await import('../messages/en-US')).default
    const zh = (await import('../messages/zh-CN')).default
    await initI18n()
    await changeLocale('en-US')
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    const noop = () => undefined
    const install = {
      open: true,
      draft: { ...emptyInstallDraft(), mode: 'zip' as const },
      submitting: false,
      unavailable: false,
      error: null,
      inspectError: null,
      zipPhase: 'idle' as const,
      zipCandidates: [],
      selectedZipPaths: [],
      bundleResult: null,
      openModal: noop,
      closeModal: noop,
      setMode: noop,
      patchDraft: noop,
      toggleZipPath: noop,
      submit: async () => false,
    }

    try {
      await act(async () => {
        root.render(createElement(SkillInstallModal, { install, categories: [] }))
      })
      const hint = win.document.getElementById('skill-install-zip-subdir-hint')
      expect(hint).not.toBeNull()
      expect(hint?.textContent).toBe(en['skills.install.zipSubdirHint'])
      expect(en['skills.install.zipSubdirHint']).toContain('/')
      expect(en['skills.install.zipSubdirHint']).toContain('\\')
      expect(zh['skills.install.zipSubdirHint']).toContain('/')
      expect(zh['skills.install.zipSubdirHint']).toContain('\\')
      const input = win.document.querySelector('input[aria-describedby="skill-install-zip-subdir-hint"]')
      expect(input).not.toBeNull()
      expect(input?.getAttribute('placeholder')).toBe('skills/example')

      await act(async () => {
        await changeLocale('zh-CN')
      })
      expect(win.document.getElementById('skill-install-zip-subdir-hint')?.textContent).toBe(
        zh['skills.install.zipSubdirHint'],
      )
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
      await changeLocale('en-US')
    }
  })
})
