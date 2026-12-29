import { describe, expect, test } from 'bun:test'
import { win } from './test-dom.test'
import zh from '../messages/zh-CN'
import type { AgentStoreApi } from '../model/store'
import type { SkillSummary } from '../model/types'

/**
 * 技能库弹窗分类筛选：
 * - pills 从当前已加载 skills 的非空 trim 分类动态派生，去重且保持首次出现顺序；
 * - 与「全部 / 我的技能 / 已启用」tab 及搜索 AND 组合，选中 / 取消即时生效；
 * - 选中分类从目录消失时回落「全部分类」，空目录不伪造任何分类选项。
 */

function zhText(key: keyof typeof zh, params: Record<string, string | number> = {}): string {
  return zh[key].replace(/\{([a-zA-Z0-9_]+)\}/g, (whole, name: string) => {
    const value = params[name]
    return value === undefined ? whole : String(value)
  })
}

async function waitFor(check: () => boolean, timeoutMs = 3000): Promise<void> {
  const { act } = await import('react')
  const start = Date.now()
  while (!check()) {
    if (Date.now() - start > timeoutMs) throw new Error('waitFor timeout')
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
  }
}

async function click(element: Element | null | undefined): Promise<void> {
  const { act } = await import('react')
  expect(element).not.toBeNull()
  await act(async () => {
    ;(element as HTMLElement).click()
  })
}

async function setInputValue(input: Element | null, value: string): Promise<void> {
  const { act } = await import('react')
  expect(input).not.toBeNull()
  const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
  await act(async () => {
    setter.call(input, value)
    input!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
  })
}

const ALL_SKILLS: SkillSummary[] = [
  {
    id: 'skill.default-video',
    label: 'Default Video',
    description: 'Always on video',
    locked: true,
    source: 'default',
    category: 'Video',
    version: 'v1',
    instructions: 'D'.repeat(12),
    bytes: 12,
    estimatedTokens: 3,
  },
  {
    id: 'skill.installed-video',
    label: 'Installed Video',
    description: 'My video skill',
    locked: false,
    source: 'installed',
    category: '  Video  ',
    version: 'v2',
    instructions: 'V'.repeat(12),
    bytes: 12,
    estimatedTokens: 3,
  },
  {
    id: 'skill.installed-writing',
    label: 'Installed Writing',
    description: 'My writing skill',
    locked: false,
    source: 'installed',
    category: 'Writing',
    version: 'v3',
    instructions: 'W'.repeat(12),
    bytes: 12,
    estimatedTokens: 3,
  },
  {
    id: 'skill.installed-blank',
    label: 'Installed Blank',
    description: 'No category',
    locked: false,
    source: 'installed',
    category: '   ',
    instructions: 'B'.repeat(12),
    bytes: 12,
    estimatedTokens: 3,
  },
  {
    id: 'skill.market-video',
    label: 'Market Video',
    description: 'Public video skill',
    locked: false,
    source: 'market',
    category: 'Video',
    instructions: 'M'.repeat(12),
    bytes: 12,
    estimatedTokens: 3,
  },
  {
    id: 'skill.market-writing',
    label: 'Market Writing',
    description: 'Public writing skill',
    locked: false,
    source: 'market',
    category: ' Writing ',
    instructions: 'P'.repeat(12),
    bytes: 12,
    estimatedTokens: 3,
  },
]

const INITIAL_SKILL_IDS = ['skill.installed-video', 'skill.installed-writing']
const ALL_SKILL_IDS = ALL_SKILLS.map((skill) => skill.id)

async function mountModal(store: AgentStoreApi) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { AgentSkillLibraryModal } = await import('./agent-skill-library-modal')
  await initI18n()
  await changeLocale('zh-CN')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(AgentSkillLibraryModal, {
        open: true,
        onClose: () => undefined,
        store,
      }),
    )
  })
  return {
    dialog: () => win.document.body.querySelector('[data-agent-skill-library]') as HTMLElement | null,
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

function categoryPills(dialog: HTMLElement): HTMLButtonElement[] {
  return Array.from(dialog.querySelectorAll<HTMLButtonElement>('[data-skill-category-filter]'))
}

function categoryValues(dialog: HTMLElement): string[] {
  return categoryPills(dialog).map((button) => button.getAttribute('data-skill-category-filter') ?? '')
}

function pressedCategories(dialog: HTMLElement): string[] {
  return categoryPills(dialog)
    .filter((button) => button.getAttribute('aria-pressed') === 'true')
    .map((button) => button.getAttribute('data-skill-category-filter') ?? '')
}

function categoryPill(dialog: HTMLElement, value: string): HTMLButtonElement | null {
  return dialog.querySelector<HTMLButtonElement>(`[data-skill-category-filter="${value}"]`)
}

function visibleIds(dialog: HTMLElement): string[] {
  return Array.from(dialog.querySelectorAll('article[data-skill-id]')).map(
    (node) => node.getAttribute('data-skill-id') ?? '',
  )
}

function tabCount(dialog: HTMLElement, tab: 'all' | 'installed' | 'enabled'): string {
  return dialog.querySelector(`[data-skill-tab="${tab}"] span:last-child`)?.textContent ?? ''
}

function searchInput(dialog: HTMLElement): Element | null {
  return dialog.querySelector('input[aria-label="' + zh['agent.skills.searchAria'] + '"]')
}

describe('AgentSkillLibraryModal 分类 pills 动态派生', () => {
  test('只展示当前已加载 skills 的 trim 非空去重分类（首次出现顺序），含全部分类且可随目录更新', async () => {
    const { createAgentStore } = await import('../model/store')
    const { act } = await import('react')
    const store = createAgentStore()
    store.setState({ skills: ALL_SKILLS, skillIds: INITIAL_SKILL_IDS })
    const page = await mountModal(store)
    try {
      const dialog = page.dialog()
      expect(dialog).not.toBeNull()

      expect(categoryValues(dialog!)).toEqual(['all', 'Video', 'Writing'])
      expect(categoryPills(dialog!).map((button) => button.textContent)).toEqual([
        zh['agent.skills.category.all'],
        'Video',
        'Writing',
      ])
      expect(pressedCategories(dialog!)).toEqual(['all'])
      expect(categoryPill(dialog!, 'all')?.getAttribute('aria-pressed')).toBe('true')
      for (const pill of categoryPills(dialog!)) {
        expect(pill.hasAttribute('aria-pressed')).toBe(true)
        expect((pill.textContent ?? '').trim()).not.toBe('')
      }
      const group = dialog!.querySelector('[data-agent-skill-categories]')
      expect(group?.getAttribute('role')).toBe('group')
      expect(group?.getAttribute('aria-label')).toBe(zh['agent.skills.category.all'])

      // 卡片分类标签同样按 trim 后展示；空白分类不出徽标也不出 pill。
      expect(
        dialog!.querySelector('[data-skill-id="skill.installed-video"] [data-skill-category-badge]')?.textContent,
      ).toBe('Video')
      expect(
        dialog!.querySelector('[data-skill-id="skill.installed-blank"] [data-skill-category-badge]'),
      ).toBeNull()

      // 目录换成另外两个任意分类：pills 跟着目录变，不残留旧分类、不出现任何写死分类。
      const swapped: SkillSummary[] = [
        {
          ...ALL_SKILLS[1]!,
          id: 'skill.gamma',
          label: 'Gamma Skill',
          description: 'Gamma category body',
          category: '  Gamma  ',
        },
        {
          ...ALL_SKILLS[2]!,
          id: 'skill.beta',
          label: 'Beta Skill',
          description: 'Beta category body',
          category: 'Beta',
        },
        {
          ...ALL_SKILLS[3]!,
          id: 'skill.gamma-again',
          label: 'Gamma Again',
          description: 'Duplicate category body',
          category: 'Gamma',
        },
      ]
      await act(async () => {
        store.setState({ skills: swapped, skillIds: [] })
      })
      await waitFor(() => categoryValues(dialog!).join(',') === 'all,Gamma,Beta')
      expect(categoryValues(dialog!)).toEqual(['all', 'Gamma', 'Beta'])
      expect(categoryValues(dialog!)).not.toContain('Video')
      expect(categoryValues(dialog!)).not.toContain('Writing')
      expect(pressedCategories(dialog!)).toEqual(['all'])
      expect(visibleIds(dialog!)).toEqual(['skill.gamma', 'skill.beta', 'skill.gamma-again'])
    } finally {
      await page.cleanup()
    }
  })

  test('空目录只保留全部分类，不伪造任何分类选项', async () => {
    const { createAgentStore } = await import('../model/store')
    const store = createAgentStore()
    store.setState({ skills: [], skillIds: [] })
    const page = await mountModal(store)
    try {
      const dialog = page.dialog()
      expect(dialog).not.toBeNull()
      expect(categoryValues(dialog!)).toEqual(['all'])
      expect(categoryPills(dialog!)).toHaveLength(1)
      expect(categoryPills(dialog!)[0]?.textContent).toBe(zh['agent.skills.category.all'])
      expect(pressedCategories(dialog!)).toEqual(['all'])
      expect(visibleIds(dialog!)).toEqual([])
      expect(dialog!.textContent).toContain(zh['agent.skills.empty.market'])
    } finally {
      await page.cleanup()
    }
  })
})

describe('AgentSkillLibraryModal 分类筛选与 tab / 搜索组合', () => {
  test('分类与全部 / 我的技能 / 已启用 tab、搜索 AND 组合；选中与取消选中即时生效且不漂移目录计数', async () => {
    const { createAgentStore } = await import('../model/store')
    const store = createAgentStore()
    store.setState({ skills: ALL_SKILLS, skillIds: INITIAL_SKILL_IDS })
    const page = await mountModal(store)
    try {
      const dialog = page.dialog()
      expect(dialog).not.toBeNull()

      const summaryBefore = dialog!.querySelector('[data-agent-skill-budget-total]')?.textContent
      expect(dialog!.textContent).toContain(zhText('agent.skills.countDefault', { n: 1 }))
      expect(dialog!.textContent).toContain(zhText('agent.skills.countEnabled', { n: 3 }))
      expect(dialog!.textContent).toContain(zhText('agent.skills.countPending', { n: 3 }))
      expect(tabCount(dialog!, 'all')).toBe('6')
      expect(tabCount(dialog!, 'installed')).toBe('3')
      expect(tabCount(dialog!, 'enabled')).toBe('3')
      expect(visibleIds(dialog!)).toEqual(ALL_SKILL_IDS)

      // 选中 Video：列表只剩 Video 技能；目录计数 / 预算摘要不随视图筛选变化。
      await click(categoryPill(dialog!, 'Video'))
      expect(visibleIds(dialog!)).toEqual([
        'skill.default-video',
        'skill.installed-video',
        'skill.market-video',
      ])
      expect(pressedCategories(dialog!)).toEqual(['Video'])
      expect(categoryPill(dialog!, 'all')?.getAttribute('aria-pressed')).toBe('false')
      expect(dialog!.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(summaryBefore)
      expect(dialog!.textContent).toContain(zhText('agent.skills.countDefault', { n: 1 }))
      expect(dialog!.textContent).toContain(zhText('agent.skills.countEnabled', { n: 3 }))
      expect(dialog!.textContent).toContain(zhText('agent.skills.countPending', { n: 3 }))
      expect(tabCount(dialog!, 'all')).toBe('6')
      expect(tabCount(dialog!, 'installed')).toBe('3')
      expect(tabCount(dialog!, 'enabled')).toBe('3')
      expect(dialog!.textContent).toContain(zhText('agent.skills.footer.market', { n: 3 }))

      // 再次点击已选分类可取消选中，回到「全部分类」；再点一次恢复 Video 筛选。
      await click(categoryPill(dialog!, 'Video'))
      expect(pressedCategories(dialog!)).toEqual(['all'])
      expect(visibleIds(dialog!)).toEqual(ALL_SKILL_IDS)
      await click(categoryPill(dialog!, 'Video'))
      expect(pressedCategories(dialog!)).toEqual(['Video'])

      // 我的技能 tab + Video：只在已加入技能里筛；搜索继续收窄 / 触发空态。
      await click(dialog!.querySelector('[data-skill-tab="installed"]'))
      expect(visibleIds(dialog!)).toEqual(['skill.installed-video'])
      expect(pressedCategories(dialog!)).toEqual(['Video'])
      await setInputValue(searchInput(dialog!), 'Installed')
      expect(visibleIds(dialog!)).toEqual(['skill.installed-video'])
      await setInputValue(searchInput(dialog!), 'Default')
      expect(visibleIds(dialog!)).toEqual([])
      expect(dialog!.textContent).toContain(zh['agent.skills.empty.installed'])
      await setInputValue(searchInput(dialog!), '')

      // 已启用 tab + Video：默认 video 与已选 video 在列；搜索只留匹配项。
      await click(dialog!.querySelector('[data-skill-tab="enabled"]'))
      expect(visibleIds(dialog!)).toEqual(['skill.default-video', 'skill.installed-video'])
      await setInputValue(searchInput(dialog!), 'Installed')
      expect(visibleIds(dialog!)).toEqual(['skill.installed-video'])
      // 切换 Writing 分类保留 tab + 搜索：命中已启用的 Installed Writing。
      await click(categoryPill(dialog!, 'Writing'))
      expect(visibleIds(dialog!)).toEqual(['skill.installed-writing'])
      expect(pressedCategories(dialog!)).toEqual(['Writing'])
      await setInputValue(searchInput(dialog!), 'Default')
      expect(visibleIds(dialog!)).toEqual([])
      expect(dialog!.textContent).toContain(zh['agent.skills.empty.enabled'])
      await setInputValue(searchInput(dialog!), '')

      // 取消选中分类：保留 Enabled tab，恢复全部已启用技能。
      await click(categoryPill(dialog!, 'all'))
      expect(pressedCategories(dialog!)).toEqual(['all'])
      expect(visibleIds(dialog!)).toEqual([
        'skill.default-video',
        'skill.installed-video',
        'skill.installed-writing',
      ])
      // 取消分类后仍与当前搜索组合。
      await setInputValue(searchInput(dialog!), 'Installed')
      expect(visibleIds(dialog!)).toEqual(['skill.installed-video', 'skill.installed-writing'])

      // 切回全部 tab：全部分类 + 搜索 Installed => 目录中命中的三个 Installed 技能。
      await click(dialog!.querySelector('[data-skill-tab="all"]'))
      expect(visibleIds(dialog!)).toEqual([
        'skill.installed-video',
        'skill.installed-writing',
        'skill.installed-blank',
      ])
      // 全部 tab + Writing + Market 搜索只命中公开 Writing。
      await click(categoryPill(dialog!, 'Writing'))
      await setInputValue(searchInput(dialog!), 'Market')
      expect(visibleIds(dialog!)).toEqual(['skill.market-writing'])
      // 我的技能 tab + Writing + Market 搜索：market 技能被 tab 排除 => 空态。
      await click(dialog!.querySelector('[data-skill-tab="installed"]'))
      expect(visibleIds(dialog!)).toEqual([])
      expect(dialog!.textContent).toContain(zh['agent.skills.empty.installed'])
      await setInputValue(searchInput(dialog!), 'writing')
      expect(visibleIds(dialog!)).toEqual(['skill.installed-writing'])
      // 已启用 tab + Writing + 搜索 writing 仍精确命中已启用 Writing。
      await click(dialog!.querySelector('[data-skill-tab="enabled"]'))
      expect(visibleIds(dialog!)).toEqual(['skill.installed-writing'])
      // 清空搜索并取消分类：回到 Enabled tab 的全部已启用技能。
      await setInputValue(searchInput(dialog!), '')
      await click(categoryPill(dialog!, 'all'))
      expect(visibleIds(dialog!)).toEqual([
        'skill.default-video',
        'skill.installed-video',
        'skill.installed-writing',
      ])
      // 回到全部 tab：全量六条，且仅「全部分类」处于选中态。
      await click(dialog!.querySelector('[data-skill-tab="all"]'))
      expect(visibleIds(dialog!)).toEqual(ALL_SKILL_IDS)
      expect(pressedCategories(dialog!)).toEqual(['all'])
    } finally {
      await page.cleanup()
    }
  })
})

describe('AgentSkillLibraryModal 选中分类消失的回落', () => {
  test('目录移除选中分类后回落全部分类，保留当前 tab + 搜索，不落入空列表或循环', async () => {
    const { createAgentStore } = await import('../model/store')
    const { act } = await import('react')
    const store = createAgentStore()
    store.setState({ skills: ALL_SKILLS, skillIds: INITIAL_SKILL_IDS })
    const page = await mountModal(store)
    try {
      const dialog = page.dialog()
      expect(dialog).not.toBeNull()
      await click(categoryPill(dialog!, 'Writing'))
      expect(visibleIds(dialog!)).toEqual(['skill.installed-writing', 'skill.market-writing'])

      // 当前 tab + 搜索与选中分类无交集：先进入空态。
      await click(dialog!.querySelector('[data-skill-tab="installed"]'))
      await setInputValue(searchInput(dialog!), 'Video')
      expect(visibleIds(dialog!)).toEqual([])
      expect(dialog!.textContent).toContain(zh['agent.skills.empty.installed'])

      // 新目录不再包含 Writing：选中值失效，回落到「全部分类」，当前 tab + 搜索仍生效。
      const withoutWriting = ALL_SKILLS.filter((skill) => (skill.category ?? '').trim() !== 'Writing')
      await act(async () => {
        store.setState({ skills: withoutWriting })
      })
      await waitFor(() => categoryValues(dialog!).join(',') === 'all,Video')
      expect(categoryValues(dialog!)).toEqual(['all', 'Video'])
      expect(pressedCategories(dialog!)).toEqual(['all'])
      expect(visibleIds(dialog!)).toEqual(['skill.installed-video'])
      expect(dialog!.textContent).not.toContain(zh['agent.skills.empty.installed'])

      // 进一步清空目录：只保留全部分类，不恢复旧分类。
      await act(async () => {
        store.setState({ skills: [], skillIds: [] })
      })
      await waitFor(() => visibleIds(dialog!).length === 0)
      expect(categoryValues(dialog!)).toEqual(['all'])
      expect(pressedCategories(dialog!)).toEqual(['all'])
      expect(visibleIds(dialog!)).toEqual([])
    } finally {
      await page.cleanup()
    }
  })
})
