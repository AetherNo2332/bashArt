import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import { createUnavailableSkillsPorts } from '../api/unavailable'
import type { SkillDetailSession } from '../hooks/use-skill-detail'
import type { SkillEditorSession } from '../hooks/use-skill-editor-drawer'
import type { SkillListQuery, SkillsPorts, SkillStatusUpdateResult } from '../model/ports'
import type { SkillItem, SkillScope, SkillStatus } from '../model/types'

/**
 * skills 作者展示与发布状态流转挂载回归：
 * - 作者昵称优先 backend authorName，空/空白回退本地化匿名作者，不泄露 owner id；
 * - 仅 ports.available && isOwner && kind=user && draft/published 提供 Publish/Unpublish；
 * - 写入口以 skill.revision 作为 expectedRevision 走 CAS，pending 防重复；
 * - 成功后重载目录并刷新已打开的详情 / 编辑抽屉；失败只在所属表面显示错误，不伪造成功。
 */

const win = new Window({ url: 'http://localhost:5274/skills' })
/** 测试内把 happy-dom 窗口视为 DOM 类型面；运行期仍是 happy-dom 节点。 */
const doc = win.document as unknown as Document
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = doc
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLDivElement = win.HTMLDivElement
scope.SVGElement = win.SVGElement
scope.Element = win.Element
scope.Node = win.Node
scope.DocumentFragment = win.DocumentFragment
scope.Event = win.Event
scope.EventTarget = win.EventTarget
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.PointerEvent = (win as unknown as { PointerEvent?: typeof win.MouseEvent }).PointerEvent ?? win.MouseEvent
scope.FocusEvent = win.FocusEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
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

class StubMutationObserver {
  observe() {}
  disconnect() {}
  unobserve() {}
}
scope.MutationObserver = (win.MutationObserver ?? StubMutationObserver) as unknown as typeof MutationObserver

const noop = () => undefined

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('en-US')
})

function cloneSkill(skill: SkillItem): SkillItem {
  return {
    ...skill,
    versions: skill.versions.map((version) => ({ ...version })),
    files: skill.files.map((file) => ({ ...file })),
  }
}

function makeSkill(overrides: Partial<SkillItem> = {}): SkillItem {
  return {
    id: 'skill-1',
    name: 'Storyboard helper',
    author: 'Ava Lin',
    category: '',
    libraryCategoryId: '',
    summary: 'Turn scripts into storyboards',
    description: '',
    kind: 'user',
    status: 'draft',
    isPrivate: true,
    isAdded: false,
    isFavorite: false,
    likeCount: 0,
    addedCount: 0,
    isOwner: true,
    revision: 7,
    versions: [],
    createdAt: 1_700_000_000_000,
    updatedAt: 1_700_000_001_000,
    files: [
      {
        path: 'SKILL.md',
        content: '# Storyboard helper',
        language: 'markdown',
        sizeBytes: 20,
        modifiedAt: 1_700_000_001_000,
      },
    ],
    ...overrides,
  }
}

function withLeakedOwnerId(skill: SkillItem, ownerId = 'owner-123e4567-e89b-12d3-a456-426614174000'): SkillItem {
  return { ...skill, ownerUserId: ownerId, owner_user_id: ownerId } as SkillItem
}

async function mountWithProviders(children: ReactElement) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { MemoryRouter } = await import('react-router-dom')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const host = doc.createElement('div')
  doc.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        TooltipProvider,
        null,
        createElement(MemoryRouter, null, children),
      ),
    )
  })
  return {
    host,
    root,
    act,
    async cleanup() {
      await act(async () => {
        root.unmount()
      })
      host.remove()
      doc.body.innerHTML = ''
    },
  }
}

async function waitFor<T>(
  read: () => T | null | undefined | false,
  label = 'condition',
  timeoutMs = 1500,
): Promise<T> {
  const { act } = await import('react')
  const deadline = Date.now() + timeoutMs
  for (;;) {
    const value = read()
    if (value) return value
    if (Date.now() > deadline) throw new Error(`waitFor timed out: ${label}`)
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 5))
    })
  }
}

async function click(element: Element | null | undefined): Promise<void> {
  if (!element) throw new Error('click target missing')
  const { act } = await import('react')
  await act(async () => {
    ;(element as HTMLElement).click()
  })
}

function textOf(element: Element | null | undefined): string {
  return element?.textContent?.trim() ?? ''
}

function detailSession(skill: SkillItem): SkillDetailSession {
  return {
    open: true,
    skill,
    loading: false,
    view: 'markdown',
    selectedPath: skill.files[0]?.path ?? null,
    openDetail: noop,
    close: noop,
    setView: noop,
    selectPath: noop,
  }
}

async function renderDetail(
  skill: SkillItem,
  props: Partial<{
    available: boolean
    publicationPending: boolean
    publicationError: boolean
    onUpdateStatus: (skill: SkillItem, nextStatus: 'published' | 'draft') => void
  }> = {},
) {
  const { createElement } = await import('react')
  const { SkillDetailModal } = await import('./skill-detail-modal')
  return mountWithProviders(
    createElement(SkillDetailModal, {
      detail: detailSession(skill),
      available: true,
      onEdit: noop,
      onOpenWorkbench: noop,
      onToggleAdded: noop,
      onToggleFavorite: noop,
      ...props,
    }),
  )
}

function editorSession(skill: SkillItem, overrides: Partial<SkillEditorSession> = {}): SkillEditorSession {
  return {
    open: true,
    skill,
    draft: { name: skill.name, categoryId: skill.category || null, summary: skill.summary },
    submitting: false,
    unavailable: false,
    error: null,
    openEditor: noop,
    close: noop,
    patchDraft: noop,
    submit: async () => true,
    ...overrides,
  }
}

async function renderEditor(
  skill: SkillItem,
  props: Partial<{
    publicationPending: boolean
    publicationError: boolean
    onUpdateStatus: (skill: SkillItem, nextStatus: 'published' | 'draft') => void
  }> = {},
  sessionOverrides: Partial<SkillEditorSession> = {},
) {
  const { createElement } = await import('react')
  const { SkillEditorDrawer } = await import('./skill-editor-drawer')
  return mountWithProviders(
    createElement(SkillEditorDrawer, {
      editor: editorSession(skill, sessionOverrides),
      categories: [],
      ...props,
    }),
  )
}

interface UpdateCall {
  id: string
  status: SkillStatus
  expectedRevision: number
  signal?: AbortSignal
}

function createServer(initialSkills: SkillItem[]) {
  let skills = initialSkills.map(cloneSkill)
  const calls = {
    listQueries: [] as SkillListQuery[],
    detailIds: [] as string[],
    updates: [] as UpdateCall[],
  }

  const applyUpdate = (
    id: string,
    status: SkillStatus,
    expectedRevision: number,
  ): SkillStatusUpdateResult => {
    const index = skills.findIndex((skill) => skill.id === id)
    if (index < 0) throw new Error('not_found')
    const current = skills[index]!
    if (current.revision !== expectedRevision) throw new Error('revision_conflict')
    const next: SkillItem = { ...current, status, revision: expectedRevision + 1 }
    skills = skills.map((skill, position) => (position === index ? next : skill))
    return { status: next.status, revision: next.revision }
  }

  const countsOf = (items: SkillItem[]): Record<SkillScope, number> => ({
    public: items.length,
    mine: items.length,
    created: items.length,
    favorites: 0,
  })

  const ports: SkillsPorts = {
    ...createUnavailableSkillsPorts(),
    available: true,
    accountScope: 'account-owner',
    listSkills: async (query) => {
      calls.listQueries.push(query)
      return {
        items: skills.map(cloneSkill),
        total: skills.length,
        counts: countsOf(skills),
      }
    },
    getSkillDetail: async (skillId) => {
      calls.detailIds.push(skillId)
      const found = skills.find((skill) => skill.id === skillId)
      return found ? cloneSkill(found) : null
    },
    updateSkillStatus: async (skillId, status, expectedRevision, signal) => {
      calls.updates.push({ id: skillId, status, expectedRevision, signal })
      return applyUpdate(skillId, status, expectedRevision)
    },
    listCategories: async () => [],
    toggleAdded: async (_skillId, added) => added,
    toggleFavorite: async (_skillId, favorite) => favorite,
    setLibraryCategory: async (_skillId, categoryId) => ({ libraryCategoryId: categoryId }),
    createCategory: async (name) => ({ id: 'cat-new', name, scope: 'personal', count: 0 }),
    deleteCategory: async () => undefined,
    deleteSkill: async () => undefined,
  }

  return {
    ports,
    calls,
    applyUpdate,
    cloneCurrent: (id: string) => {
      const found = skills.find((skill) => skill.id === id)
      return found ? cloneSkill(found) : null
    },
    setSkills: (next: SkillItem[]) => {
      skills = next.map(cloneSkill)
    },
  }
}

async function renderPage(ports: SkillsPorts) {
  const { createElement } = await import('react')
  const { SkillsPage } = await import('./skills-page')
  return mountWithProviders(createElement(SkillsPage, { ports }))
}

describe('skills 作者展示', () => {
  test('SkillCard 优先 authorName，空/空白显示回退且不泄露 owner id', async () => {
    const { createElement } = await import('react')
    const { SkillCard } = await import('./skill-card')
    const en = (await import('../messages/en-US')).default
    const named = withLeakedOwnerId(makeSkill({ id: 'named', author: '  Ava Lin  ' }))
    const empty = withLeakedOwnerId(makeSkill({ id: 'empty', author: '' }))
    const blank = withLeakedOwnerId(makeSkill({ id: 'blank', author: '   ' }))
    const cardProps = {
      available: true,
      onDetail: noop,
      onToggleAdded: noop,
      onToggleFavorite: noop,
      onEdit: noop,
      onDelete: noop,
      onOpenWorkbench: noop,
    }
    const mounted = await mountWithProviders(
      createElement(
        'div',
        null,
        createElement(SkillCard, { ...cardProps, skill: named }),
        createElement(SkillCard, { ...cardProps, skill: empty }),
        createElement(SkillCard, { ...cardProps, skill: blank }),
      ),
    )
    try {
      const authors = Array.from(mounted.host.querySelectorAll('[data-skill-author]')).map((node) =>
        textOf(node),
      )
      expect(authors).toEqual([
        'Author Ava Lin',
        en['skills.card.authorFallback'],
        en['skills.card.authorFallback'],
      ])
      expect(mounted.host.textContent ?? '').not.toContain('123e4567')
      expect(mounted.host.textContent ?? '').not.toContain('owner-123')
      expect(en['skills.card.authorFallback']).toBe('Unknown author')
    } finally {
      await mounted.cleanup()
    }
  })

  test('SkillDetailModal 优先 authorName，空/空白显示回退且不泄露 owner id', async () => {
    const en = (await import('../messages/en-US')).default
    const named = withLeakedOwnerId(makeSkill({ id: 'named', author: 'Ava Lin' }))
    const mounted = await renderDetail(named)
    try {
      const dialog = doc.querySelector('[role="dialog"]')
      expect(textOf(dialog?.querySelector('[data-skill-author]'))).toBe('Author Ava Lin')
      expect(doc.body.textContent ?? '').not.toContain('123e4567')
    } finally {
      await mounted.cleanup()
    }

    const empty = withLeakedOwnerId(makeSkill({ id: 'empty', author: '  ' }))
    const second = await renderDetail(empty)
    try {
      const dialog = doc.querySelector('[role="dialog"]')
      expect(textOf(dialog?.querySelector('[data-skill-author]'))).toBe(
        en['skills.card.authorFallback'],
      )
      expect(doc.body.textContent ?? '').not.toContain('123e4567')
      expect(doc.body.textContent ?? '').not.toContain('owner-123')
    } finally {
      await second.cleanup()
    }
  })
})

describe('skills 发布状态控件', () => {
  test('SkillCard 仅对 owner 的 draft/published user 技能显示 Publish/Unpublish', async () => {
    const { createElement } = await import('react')
    const { SkillCard } = await import('./skill-card')
    const baseProps = {
      onDetail: noop,
      onToggleAdded: noop,
      onToggleFavorite: noop,
      onEdit: noop,
      onDelete: noop,
      onOpenWorkbench: noop,
    }
    const calls: Array<{ id: string; status: string }> = []
    const onUpdateStatus = (skill: SkillItem, nextStatus: 'published' | 'draft') => {
      calls.push({ id: skill.id, status: nextStatus })
    }
    const skills: SkillItem[] = [
      makeSkill({ id: 'draft', status: 'draft', revision: 3 }),
      makeSkill({ id: 'published', status: 'published', revision: 4 }),
      makeSkill({ id: 'disabled', status: 'disabled', revision: 5 }),
      makeSkill({ id: 'not-owner', status: 'draft', revision: 6, isOwner: false }),
      makeSkill({ id: 'marketplace', status: 'published', revision: 7, kind: 'marketplace' }),
      makeSkill({ id: 'system', status: 'draft', revision: 8, kind: 'system' }),
    ]
    const mounted = await mountWithProviders(
      createElement(
        'div',
        null,
        skills.map((skill) =>
          createElement(SkillCard, {
            ...baseProps,
            key: skill.id,
            skill,
            available: true,
            onUpdateStatus,
          }),
        ),
      ),
    )
    try {
      const actions = Array.from(
        mounted.host.querySelectorAll('[data-skill-status-surface="card"][data-skill-status-action]'),
      ) as unknown as HTMLButtonElement[]
      expect(actions.map((button) => button.getAttribute('data-skill-id'))).toEqual([
        'draft',
        'published',
      ])
      expect(actions.map((button) => button.getAttribute('data-skill-status-action'))).toEqual([
        'publish',
        'withdraw',
      ])
      expect(actions.map((button) => button.getAttribute('data-skill-status-target'))).toEqual([
        'published',
        'draft',
      ])
      expect(actions.map((button) => textOf(button))).toEqual(['Publish', 'Unpublish'])

      await click(actions[0])
      await click(actions[1])
      expect(calls).toEqual([
        { id: 'draft', status: 'published' },
        { id: 'published', status: 'draft' },
      ])
      expect(
        mounted.host.querySelector('[data-skill-id="disabled"][data-skill-status-action]'),
      ).toBeNull()
      expect(
        mounted.host.querySelector('[data-skill-id="not-owner"][data-skill-status-action]'),
      ).toBeNull()
    } finally {
      await mounted.cleanup()
    }

    const unavailableMount = await mountWithProviders(
      createElement(SkillCard, {
        ...baseProps,
        skill: makeSkill({ id: 'unavailable', status: 'draft' }),
        available: false,
      }),
    )
    try {
      expect(unavailableMount.host.querySelector('[data-skill-status-action]')).toBeNull()
    } finally {
      await unavailableMount.cleanup()
    }
  })

  test('SkillCard pending 时禁用按钮且不再触发回调', async () => {
    const { createElement } = await import('react')
    const { SkillCard } = await import('./skill-card')
    let clicks = 0
    const mounted = await mountWithProviders(
      createElement(SkillCard, {
        skill: makeSkill({ id: 'pending', status: 'draft' }),
        available: true,
        onDetail: noop,
        onToggleAdded: noop,
        onToggleFavorite: noop,
        onEdit: noop,
        onDelete: noop,
        onOpenWorkbench: noop,
        publicationPending: true,
        onUpdateStatus: () => {
          clicks += 1
        },
      }),
    )
    try {
      const action = mounted.host.querySelector(
        '[data-skill-status-action="publish"]',
      ) as HTMLButtonElement | null
      expect(action).not.toBeNull()
      expect(action?.disabled).toBe(true)
      expect(action?.getAttribute('aria-busy')).toBe('true')
      await click(action)
      expect(clicks).toBe(0)
    } finally {
      await mounted.cleanup()
    }
  })

  test('SkillDetailModal 提供 owner 发布/撤回、内嵌失败提示并隐藏无资格动作', async () => {
    const en = (await import('../messages/en-US')).default
    const draft = makeSkill({ id: 'detail-draft', status: 'draft', revision: 11 })
    const calls: Array<{ id: string; status: string }> = []
    const mounted = await renderDetail(draft, {
      onUpdateStatus: (skill, nextStatus) => calls.push({ id: skill.id, status: nextStatus }),
    })
    try {
      const action = doc.querySelector(
        '[role="dialog"] [data-skill-status-surface="detail"][data-skill-status-action]',
      ) as HTMLButtonElement | null
      expect(action?.getAttribute('data-skill-status-action')).toBe('publish')
      expect(action?.getAttribute('data-skill-status-target')).toBe('published')
      expect(textOf(action)).toBe('Publish')
      await click(action)
      expect(calls).toEqual([{ id: 'detail-draft', status: 'published' }])
      expect(doc.querySelector('[data-skill-status-error="detail"]')).toBeNull()
    } finally {
      await mounted.cleanup()
    }

    const published = makeSkill({ id: 'detail-published', status: 'published', revision: 12 })
    const errorMount = await renderDetail(published, {
      publicationError: true,
      publicationPending: true,
      onUpdateStatus: () => {
        throw new Error('should not be clickable while pending')
      },
    })
    try {
      const action = doc.querySelector(
        '[role="dialog"] [data-skill-status-surface="detail"][data-skill-status-action]',
      ) as HTMLButtonElement | null
      expect(action?.getAttribute('data-skill-status-action')).toBe('withdraw')
      expect(action?.getAttribute('data-skill-status-target')).toBe('draft')
      expect(textOf(action)).toBe('Unpublish')
      expect(action?.disabled).toBe(true)
      const alert = doc.querySelector('[role="alert"][data-skill-status-error="detail"]')
      expect(textOf(alert)).toBe(en['skills.status.updateFailed'])
      expect(doc.querySelector('[data-skill-status-error="page"]')).toBeNull()
    } finally {
      await errorMount.cleanup()
    }

    const ineligible = [
      makeSkill({ id: 'detail-disabled', status: 'disabled' }),
      makeSkill({ id: 'detail-not-owner', isOwner: false }),
      makeSkill({ id: 'detail-marketplace', kind: 'marketplace' }),
      makeSkill({ id: 'detail-system', kind: 'system' }),
    ]
    for (const skill of ineligible) {
      const mount = await renderDetail(skill)
      try {
        expect(doc.querySelector('[data-skill-status-action]')).toBeNull()
      } finally {
        await mount.cleanup()
      }
    }

    const unavailable = await renderDetail(makeSkill({ id: 'detail-unavailable' }), {
      available: false,
    })
    try {
      expect(doc.querySelector('[data-skill-status-action]')).toBeNull()
    } finally {
      await unavailable.cleanup()
    }
  })

  test('SkillEditorDrawer 提供 owner 发布/撤回、内嵌失败提示并隐藏无资格动作', async () => {
    const en = (await import('../messages/en-US')).default
    const draft = makeSkill({ id: 'editor-draft', status: 'draft', revision: 21 })
    const calls: Array<{ id: string; status: string }> = []
    const mounted = await renderEditor(draft, {
      onUpdateStatus: (skill, nextStatus) => calls.push({ id: skill.id, status: nextStatus }),
    })
    try {
      const action = doc.querySelector(
        '[role="dialog"] [data-skill-status-surface="editor"][data-skill-status-action]',
      ) as HTMLButtonElement | null
      expect(action?.getAttribute('data-skill-status-action')).toBe('publish')
      expect(textOf(action)).toBe('Publish')
      await click(action)
      expect(calls).toEqual([{ id: 'editor-draft', status: 'published' }])
      expect(doc.querySelector('[data-skill-status-error="editor"]')).toBeNull()
    } finally {
      await mounted.cleanup()
    }

    const published = makeSkill({ id: 'editor-published', status: 'published', revision: 22 })
    const errorMount = await renderEditor(published, {
      publicationError: true,
      publicationPending: true,
      onUpdateStatus: () => {
        throw new Error('should not be clickable while pending')
      },
    })
    try {
      const action = doc.querySelector(
        '[role="dialog"] [data-skill-status-surface="editor"][data-skill-status-action]',
      ) as HTMLButtonElement | null
      expect(action?.getAttribute('data-skill-status-action')).toBe('withdraw')
      expect(textOf(action)).toBe('Unpublish')
      expect(action?.disabled).toBe(true)
      const alert = doc.querySelector('[role="alert"][data-skill-status-error="editor"]')
      expect(textOf(alert)).toBe(en['skills.status.updateFailed'])
    } finally {
      await errorMount.cleanup()
    }

    const ineligible = [
      makeSkill({ id: 'editor-disabled', status: 'disabled' }),
      makeSkill({ id: 'editor-not-owner', isOwner: false }),
      makeSkill({ id: 'editor-marketplace', kind: 'marketplace' }),
      makeSkill({ id: 'editor-system', kind: 'system' }),
    ]
    for (const skill of ineligible) {
      const mount = await renderEditor(skill)
      try {
        expect(doc.querySelector('[data-skill-status-action]')).toBeNull()
      } finally {
        await mount.cleanup()
      }
    }

    const unavailable = await renderEditor(makeSkill({ id: 'editor-unavailable' }), {}, {
      unavailable: true,
    })
    try {
      expect(doc.querySelector('[data-skill-status-action]')).toBeNull()
    } finally {
      await unavailable.cleanup()
    }
  })
})

async function findCardTitleButton(host: HTMLElement, name: string): Promise<HTMLButtonElement> {
  return waitFor(
    () =>
      (Array.from(host.querySelectorAll('article button')).find(
        (button) => textOf(button) === name,
      ) as HTMLButtonElement | undefined) ?? null,
    `card title button ${name}`,
  )
}

async function openDetailFromCard(host: HTMLElement, name = 'Storyboard helper'): Promise<Element> {
  await click(await findCardTitleButton(host, name))
  await waitFor(() => doc.querySelector('[role="dialog"]'), 'detail dialog')
  return doc.querySelector('[role="dialog"]')!
}

async function openEditorFromDetail(): Promise<void> {
  const dialog = await waitFor(() => doc.querySelector('[role="dialog"]'), 'detail dialog')
  const edit = Array.from(dialog.querySelectorAll('button')).find(
    (button) => textOf(button) === 'Edit',
  )
  await click(edit)
  await waitFor(
    () => doc.querySelector('[data-skill-status-surface="editor"]'),
    'editor drawer',
  )
}

describe('SkillsPage 发布状态接线', () => {
  test('卡片发布：pending 防重复，成功按 CAS 回执重载目录并推进 revision', async () => {
    const server = createServer([makeSkill({ id: 'card-1', status: 'draft', revision: 7 })])
    const gates: Array<() => void> = []
    const updates: UpdateCall[] = []
    const ports: SkillsPorts = {
      ...server.ports,
      updateSkillStatus: async (id, status, expectedRevision, signal) => {
        updates.push({ id, status, expectedRevision, signal })
        await new Promise<void>((resolve) => gates.push(resolve))
        return server.applyUpdate(id, status, expectedRevision)
      },
    }
    const mounted = await renderPage(ports)
    try {
      const publish = await waitFor(
        () =>
          mounted.host.querySelector(
            '[data-skill-status-surface="card"][data-skill-status-action="publish"]',
          ) as HTMLButtonElement | null,
        'card publish button',
      )
      await click(publish)
      expect(updates).toHaveLength(1)
      expect(updates[0]).toMatchObject({
        id: 'card-1',
        status: 'published',
        expectedRevision: 7,
      })
      expect(updates[0]?.signal?.aborted).toBe(false)

      const pending = mounted.host.querySelector(
        '[data-skill-status-surface="card"][data-skill-status-action="publish"]',
      ) as HTMLButtonElement | null
      expect(pending?.disabled).toBe(true)
      expect(pending?.getAttribute('aria-busy')).toBe('true')
      await click(pending)
      expect(updates).toHaveLength(1)

      await mounted.act(async () => {
        gates.shift()?.()
      })
      const withdraw = await waitFor(
        () =>
          mounted.host.querySelector(
            '[data-skill-status-surface="card"][data-skill-status-action="withdraw"]',
          ) as HTMLButtonElement | null,
        'card withdraw button',
      )
      expect(textOf(withdraw)).toBe('Unpublish')
      expect(server.calls.listQueries.length).toBeGreaterThanOrEqual(2)
      expect(server.calls.detailIds).toHaveLength(0)
      expect(withdraw.disabled).toBe(false)

      await click(withdraw)
      expect(updates).toHaveLength(2)
      expect(updates[1]).toMatchObject({
        id: 'card-1',
        status: 'draft',
        expectedRevision: 8,
      })
      await mounted.act(async () => {
        gates.shift()?.()
      })
      await waitFor(
        () =>
          mounted.host.querySelector(
            '[data-skill-status-surface="card"][data-skill-status-action="publish"]',
          ),
        'card publish after withdraw',
      )
      expect(server.calls.listQueries.length).toBeGreaterThanOrEqual(3)
    } finally {
      await mounted.cleanup()
    }
  })

  test('卡片发布失败：页面显示本地化错误、不重载也不改写本地状态，重试沿用原 revision', async () => {
    const server = createServer([
      makeSkill({ id: 'card-fail', status: 'draft', revision: 7 }),
    ])
    const en = (await import('../messages/en-US')).default
    const updates: UpdateCall[] = []
    let shouldFail = true
    const ports: SkillsPorts = {
      ...server.ports,
      updateSkillStatus: async (id, status, expectedRevision, signal) => {
        updates.push({ id, status, expectedRevision, signal })
        if (shouldFail) throw new Error('simulated outage')
        return server.applyUpdate(id, status, expectedRevision)
      },
    }
    const mounted = await renderPage(ports)
    try {
      const publish = await waitFor(
        () =>
          mounted.host.querySelector(
            '[data-skill-status-surface="card"][data-skill-status-action="publish"]',
          ) as HTMLButtonElement | null,
        'card publish button',
      )
      await click(publish)
      const alert = await waitFor(
        () => mounted.host.querySelector('[role="alert"][data-skill-status-error="page"]'),
        'page publication error',
      )
      expect(textOf(alert)).toBe(en['skills.status.updateFailed'])
      expect(server.calls.listQueries).toHaveLength(1)
      expect(server.cloneCurrent('card-fail')?.status).toBe('draft')

      const stillPublish = mounted.host.querySelector(
        '[data-skill-status-surface="card"][data-skill-status-action="publish"]',
      ) as HTMLButtonElement | null
      expect(stillPublish).not.toBeNull()
      expect(stillPublish?.disabled).toBe(false)
      expect(textOf(stillPublish)).toBe('Publish')

      shouldFail = false
      await click(stillPublish)
      await waitFor(
        () =>
          mounted.host.querySelector(
            '[data-skill-status-surface="card"][data-skill-status-action="withdraw"]',
          ),
        'card withdraw after retry',
      )
      expect(updates).toHaveLength(2)
      expect(updates.map((call) => call.expectedRevision)).toEqual([7, 7])
      expect(updates.map((call) => call.status)).toEqual(['published', 'published'])
      expect(server.calls.listQueries.length).toBeGreaterThanOrEqual(2)
      expect(mounted.host.querySelector('[data-skill-status-error="page"]')).toBeNull()
    } finally {
      await mounted.cleanup()
    }
  })

  test('详情发布与撤回：成功后刷新打开的快照与 revision，详情按钮可继续流转', async () => {
    const server = createServer([
      makeSkill({ id: 'detail-1', status: 'draft', revision: 7 }),
    ])
    const mounted = await renderPage(server.ports)
    try {
      await openDetailFromCard(mounted.host)
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
          ),
        'detail publish button',
      )
      await waitFor(() => server.calls.detailIds.length >= 1, 'initial detail fetch')

      await click(
        doc.querySelector(
          '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
        ),
      )
      const withdraw = await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="detail"][data-skill-status-action="withdraw"]',
          ) as HTMLButtonElement | null,
        'detail withdraw button',
      )
      expect(textOf(withdraw)).toBe('Unpublish')
      expect(server.calls.updates).toHaveLength(1)
      expect(server.calls.updates[0]).toMatchObject({
        id: 'detail-1',
        status: 'published',
        expectedRevision: 7,
      })
      expect(server.calls.listQueries.length).toBeGreaterThanOrEqual(2)
      expect(server.calls.detailIds.length).toBeGreaterThanOrEqual(2)

      await click(withdraw)
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
          ),
        'detail publish after withdraw',
      )
      expect(server.calls.updates).toHaveLength(2)
      expect(server.calls.updates[1]).toMatchObject({
        id: 'detail-1',
        status: 'draft',
        expectedRevision: 8,
      })
      // 卡片也随目录重载改为可发布。
      await waitFor(
        () =>
          mounted.host.querySelector(
            '[data-skill-status-surface="card"][data-skill-status-action="publish"]',
          ),
        'card publish after detail withdraw',
      )
    } finally {
      await mounted.cleanup()
    }
  })

  test('详情刷新读到旧快照时，仍以 CAS 回执的 revision 覆盖，避免旧 revision 重放', async () => {
    const initial = makeSkill({ id: 'stale-1', status: 'draft', revision: 7 })
    const stale = cloneSkill(initial)
    const server = createServer([initial])
    const ports: SkillsPorts = {
      ...server.ports,
      getSkillDetail: async (skillId) => {
        server.calls.detailIds.push(skillId)
        return cloneSkill(stale)
      },
    }
    const mounted = await renderPage(ports)
    try {
      await openDetailFromCard(mounted.host)
      await waitFor(() => server.calls.detailIds.length >= 1, 'initial stale detail fetch')
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
          ),
        'detail publish button',
      )
      await click(
        doc.querySelector(
          '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
        ),
      )
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="detail"][data-skill-status-action="withdraw"]',
          ),
        'detail withdraw after stale refresh',
      )
      expect(stale.status).toBe('draft')
      expect(stale.revision).toBe(7)
      expect(server.calls.updates[0]).toMatchObject({ expectedRevision: 7 })

      await click(
        doc.querySelector(
          '[data-skill-status-surface="detail"][data-skill-status-action="withdraw"]',
        ),
      )
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
          ),
        'detail publish after stale refresh withdraw',
      )
      expect(server.calls.updates).toHaveLength(2)
      expect(server.calls.updates[1]).toMatchObject({
        status: 'draft',
        expectedRevision: 8,
      })
    } finally {
      await mounted.cleanup()
    }
  })

  test('详情发布失败：错误显示在弹窗内，不重载目录也不伪造状态，重试沿用原 revision', async () => {
    const server = createServer([
      makeSkill({ id: 'detail-fail', status: 'draft', revision: 5 }),
    ])
    const en = (await import('../messages/en-US')).default
    const updates: UpdateCall[] = []
    let shouldFail = true
    const ports: SkillsPorts = {
      ...server.ports,
      updateSkillStatus: async (id, status, expectedRevision, signal) => {
        updates.push({ id, status, expectedRevision, signal })
        if (shouldFail) throw new Error('simulated outage')
        return server.applyUpdate(id, status, expectedRevision)
      },
    }
    const mounted = await renderPage(ports)
    try {
      await openDetailFromCard(mounted.host)
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
          ),
        'detail publish button',
      )
      await waitFor(() => server.calls.detailIds.length >= 1, 'initial detail fetch')
      await click(
        doc.querySelector(
          '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
        ),
      )
      const alert = await waitFor(
        () => doc.querySelector('[role="alert"][data-skill-status-error="detail"]'),
        'detail publication error',
      )
      expect(textOf(alert)).toBe(en['skills.status.updateFailed'])
      expect(doc.querySelector('[data-skill-status-error="page"]')).toBeNull()
      expect(server.calls.listQueries).toHaveLength(1)
      expect(server.calls.detailIds).toHaveLength(1)
      expect(server.calls.updates).toHaveLength(0)
      expect(server.cloneCurrent('detail-fail')?.status).toBe('draft')

      const stillPublish = doc.querySelector(
        '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
      ) as HTMLButtonElement | null
      expect(stillPublish).not.toBeNull()
      expect(stillPublish?.disabled).toBe(false)
      expect(textOf(stillPublish)).toBe('Publish')
      expect(
        mounted.host.querySelector(
          '[data-skill-status-surface="card"][data-skill-status-action="publish"]',
        ),
      ).not.toBeNull()

      shouldFail = false
      await click(stillPublish)
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="detail"][data-skill-status-action="withdraw"]',
          ),
        'detail withdraw after retry',
      )
      expect(updates).toHaveLength(2)
      expect(updates.map((call) => call.expectedRevision)).toEqual([5, 5])
      expect(doc.querySelector('[data-skill-status-error="detail"]')).toBeNull()
      expect(server.calls.listQueries.length).toBeGreaterThanOrEqual(2)
    } finally {
      await mounted.cleanup()
    }
  })

  test('抽屉发布/撤回：成功后同步刷新详情与抽屉快照，可继续用新 revision 操作', async () => {
    const server = createServer([
      makeSkill({ id: 'editor-page', status: 'draft', revision: 9 }),
    ])
    const mounted = await renderPage(server.ports)
    try {
      await openDetailFromCard(mounted.host)
      await waitFor(() => server.calls.detailIds.length >= 1, 'initial detail fetch')
      await openEditorFromDetail()
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="editor"][data-skill-status-action="publish"]',
          ),
        'editor publish button',
      )
      expect(doc.querySelectorAll('[role="dialog"]').length).toBeGreaterThanOrEqual(2)

      await click(
        doc.querySelector(
          '[data-skill-status-surface="editor"][data-skill-status-action="publish"]',
        ),
      )
      const editorWithdraw = await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="editor"][data-skill-status-action="withdraw"]',
          ) as HTMLButtonElement | null,
        'editor withdraw button',
      )
      expect(textOf(editorWithdraw)).toBe('Unpublish')
      expect(
        doc.querySelector(
          '[data-skill-status-surface="detail"][data-skill-status-action="withdraw"]',
        ),
      ).not.toBeNull()
      expect(server.calls.updates[0]).toMatchObject({
        id: 'editor-page',
        status: 'published',
        expectedRevision: 9,
      })

      await click(editorWithdraw)
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="editor"][data-skill-status-action="publish"]',
          ),
        'editor publish after withdraw',
      )
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
          ),
        'detail publish after editor withdraw',
      )
      expect(server.calls.updates).toHaveLength(2)
      expect(server.calls.updates[1]).toMatchObject({
        id: 'editor-page',
        status: 'draft',
        expectedRevision: 10,
      })
      expect(server.calls.listQueries.length).toBeGreaterThanOrEqual(3)
      // 抽屉仍在，且以服务端回执后的新状态展示。
      expect(doc.body.textContent ?? '').toContain('Edit skill')
    } finally {
      await mounted.cleanup()
    }
  })

  test('抽屉发布失败：错误显示在抽屉内，不重载目录、不改写弹窗/抽屉状态，重试沿用原 revision', async () => {
    const server = createServer([
      makeSkill({ id: 'editor-fail', status: 'published', revision: 4 }),
    ])
    const en = (await import('../messages/en-US')).default
    const updates: UpdateCall[] = []
    let shouldFail = true
    const ports: SkillsPorts = {
      ...server.ports,
      updateSkillStatus: async (id, status, expectedRevision, signal) => {
        updates.push({ id, status, expectedRevision, signal })
        if (shouldFail) throw new Error('simulated outage')
        return server.applyUpdate(id, status, expectedRevision)
      },
    }
    const mounted = await renderPage(ports)
    try {
      await openDetailFromCard(mounted.host)
      await waitFor(() => server.calls.detailIds.length >= 1, 'initial detail fetch')
      await openEditorFromDetail()
      const withdraw = await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="editor"][data-skill-status-action="withdraw"]',
          ) as HTMLButtonElement | null,
        'editor withdraw button',
      )
      expect(textOf(withdraw)).toBe('Unpublish')
      await click(withdraw)
      const alert = await waitFor(
        () => doc.querySelector('[role="alert"][data-skill-status-error="editor"]'),
        'editor publication error',
      )
      expect(textOf(alert)).toBe(en['skills.status.updateFailed'])
      expect(doc.querySelector('[data-skill-status-error="detail"]')).toBeNull()
      expect(doc.querySelector('[data-skill-status-error="page"]')).toBeNull()
      expect(server.calls.listQueries).toHaveLength(1)
      expect(server.calls.detailIds).toHaveLength(1)
      expect(server.cloneCurrent('editor-fail')?.status).toBe('published')

      const stillWithdraw = doc.querySelector(
        '[data-skill-status-surface="editor"][data-skill-status-action="withdraw"]',
      ) as HTMLButtonElement | null
      expect(stillWithdraw).not.toBeNull()
      expect(stillWithdraw?.disabled).toBe(false)
      expect(textOf(stillWithdraw)).toBe('Unpublish')
      expect(
        doc.querySelector(
          '[data-skill-status-surface="detail"][data-skill-status-action="withdraw"]',
        ),
      ).not.toBeNull()

      shouldFail = false
      await click(stillWithdraw)
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="editor"][data-skill-status-action="publish"]',
          ),
        'editor publish after retry',
      )
      expect(updates).toHaveLength(2)
      expect(updates.map((call) => call.expectedRevision)).toEqual([4, 4])
      expect(updates.map((call) => call.status)).toEqual(['draft', 'draft'])
      expect(doc.querySelector('[data-skill-status-error="editor"]')).toBeNull()
      expect(server.calls.listQueries.length).toBeGreaterThanOrEqual(2)
      await waitFor(
        () =>
          doc.querySelector(
            '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
          ),
        'detail publish after editor retry',
      )
    } finally {
      await mounted.cleanup()
    }
  })

  test('不向非 owner、disabled、非 user 范围技能提供动作；未接入时全部隐藏', async () => {
    const server = createServer([
      makeSkill({ id: 'eligible-draft', status: 'draft', revision: 1 }),
      makeSkill({ id: 'eligible-published', status: 'published', revision: 2 }),
      makeSkill({ id: 'disabled', status: 'disabled', revision: 3 }),
      makeSkill({ id: 'not-owner', status: 'draft', revision: 4, isOwner: false }),
      makeSkill({ id: 'marketplace', status: 'published', revision: 5, kind: 'marketplace' }),
      makeSkill({ id: 'system', status: 'draft', revision: 6, kind: 'system' }),
    ])
    const mounted = await renderPage(server.ports)
    try {
      await waitFor(
        () => mounted.host.querySelectorAll('article').length === 6,
        'six skill cards',
      )
      const actions = Array.from(
        mounted.host.querySelectorAll('[data-skill-status-surface="card"][data-skill-status-action]'),
      )
      expect(actions.map((button) => button.getAttribute('data-skill-id')).sort()).toEqual([
        'eligible-draft',
        'eligible-published',
      ])
      expect(
        mounted.host.querySelector('[data-skill-id="disabled"][data-skill-status-action]'),
      ).toBeNull()
      expect(
        mounted.host.querySelector('[data-skill-id="not-owner"][data-skill-status-action]'),
      ).toBeNull()
      expect(
        mounted.host.querySelector('[data-skill-id="marketplace"][data-skill-status-action]'),
      ).toBeNull()
      expect(
        mounted.host.querySelector('[data-skill-id="system"][data-skill-status-action]'),
      ).toBeNull()
    } finally {
      await mounted.cleanup()
    }

    const unavailableServer = createServer([
      makeSkill({ id: 'unavailable', status: 'draft', revision: 1 }),
    ])
    const unavailableMount = await renderPage({
      ...unavailableServer.ports,
      available: false,
    })
    try {
      await waitFor(() => unavailableMount.host.querySelector('article'), 'unavailable card')
      expect(unavailableMount.host.querySelector('[data-skill-status-action]')).toBeNull()
    } finally {
      await unavailableMount.cleanup()
    }
  })

  test('卸载会中止在途发布写入并忽略迟到的成功回执', async () => {
    const server = createServer([
      makeSkill({ id: 'unmount-1', status: 'draft', revision: 1 }),
    ])
    const updates: UpdateCall[] = []
    let resolveUpdate: ((value: SkillStatusUpdateResult) => void) | undefined
    const ports: SkillsPorts = {
      ...server.ports,
      updateSkillStatus: async (id, status, expectedRevision, signal) => {
        updates.push({ id, status, expectedRevision, signal })
        return new Promise<SkillStatusUpdateResult>((resolve) => {
          resolveUpdate = resolve
        })
      },
    }
    const mounted = await renderPage(ports)
    const { act } = await import('react')
    try {
      const publish = await waitFor(
        () =>
          mounted.host.querySelector(
            '[data-skill-status-surface="card"][data-skill-status-action="publish"]',
          ) as HTMLButtonElement | null,
        'card publish button',
      )
      await click(publish)
      expect(updates).toHaveLength(1)
      expect(updates[0]?.signal?.aborted).toBe(false)
      await mounted.cleanup()
      expect(updates[0]?.signal?.aborted).toBe(true)
      await act(async () => {
        resolveUpdate?.({ status: 'published', revision: 2 })
        await Promise.resolve()
      })
      expect(updates).toHaveLength(1)
      expect(server.calls.listQueries).toHaveLength(1)
    } finally {
      await mounted.cleanup()
    }
  })

  test('写入在途时关闭详情，迟到成功不会重新打开弹窗或用旧快照回填', async () => {
    const server = createServer([
      makeSkill({ id: 'closed-1', status: 'draft', revision: 6 }),
    ])
    const gate = { resolve: undefined as (() => void) | undefined }
    const ports: SkillsPorts = {
      ...server.ports,
      updateSkillStatus: async (id, status, expectedRevision, signal) => {
        server.calls.updates.push({ id, status, expectedRevision, signal })
        await new Promise<void>((resolve) => {
          gate.resolve = resolve
        })
        return server.applyUpdate(id, status, expectedRevision)
      },
    }
    const mounted = await renderPage(ports)
    try {
      await openDetailFromCard(mounted.host)
      await waitFor(() => server.calls.detailIds.length >= 1, 'initial detail fetch')
      await click(
        doc.querySelector(
          '[data-skill-status-surface="detail"][data-skill-status-action="publish"]',
        ),
      )
      const close = doc.querySelector(
        '[role="dialog"] button[aria-label="Close"]',
      )
      await click(close)
      await waitFor(() => doc.querySelector('[role="dialog"]') === null, 'dialog closed')

      await mounted.act(async () => {
        gate.resolve?.()
      })
      await waitFor(() => server.calls.listQueries.length >= 2, 'library reload after close')
      expect(doc.querySelector('[role="dialog"]')).toBeNull()
      expect(server.calls.detailIds).toHaveLength(1)
      await waitFor(
        () =>
          mounted.host.querySelector(
            '[data-skill-status-surface="card"][data-skill-status-action="withdraw"]',
          ),
        'card withdraw after closed detail success',
      )
    } finally {
      await mounted.cleanup()
    }
  })
})
