import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { buildSkillPromptBudget, SKILL_PROMPT_CHAR_LIMIT } from '@/lib/skill-prompt-budget'
import type { AdminPorts } from '../model/ports'
import type {
  AdminAgentSkillDefaultItem,
  AdminAgentSkillDefaultsSnapshot,
  AdminSkillCurationSnapshot,
  AdminSkillDetail,
  AdminSkillVersion,
} from '../model/types'

const win = new Window({ url: 'http://localhost:5274/admin/skills' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
scope.SVGElement = win.SVGElement
scope.DocumentFragment = win.DocumentFragment
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (cb: (time: number) => void) => setTimeout(() => cb(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true
scope.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
}

let _act: typeof import('react')['act']
let _createElement: typeof import('react')['createElement']
let _createRoot: typeof import('react-dom/client')['createRoot']
let createUnavailableAdminPorts: typeof import('../api/unavailable-ports')['createUnavailableAdminPorts']
let SkillsAdminPanel: typeof import('./skills-admin-panel')['SkillsAdminPanel']
let SkillEditPanel: typeof import('./skill-edit-panel')['SkillEditPanel']
let SkillCurationPanel: typeof import('./skill-curation-panel')['SkillCurationPanel']
let zh: typeof import('../messages/zh-CN')['default']

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ SkillsAdminPanel } = await import('./skills-admin-panel'))
  ;({ SkillEditPanel } = await import('./skill-edit-panel'))
  ;({ SkillCurationPanel } = await import('./skill-curation-panel'))
  zh = (await import('../messages/zh-CN')).default
})

const SKILL_DETAIL: AdminSkillDetail = {
  id: 'sk-1',
  slug: 'storyboard',
  ownerUserId: 'u-1',
  scope: 'marketplace',
  name: '分镜助手',
  summary: '自动生成分镜',
  status: 'published',
  tags: ['drama'],
  iconResourceId: '',
  categoryId: 'cat-1',
  currentVersionId: 'ver-1',
  versionLabel: '1.0.0',
  fileCount: 1,
  totalBytes: 20,
  revision: 2,
  createdAt: '2026-12-20T00:00:00Z',
  updatedAt: '2026-12-20T00:00:00Z',
  versions: [],
  files: [
    {
      id: 'f-1',
      skillId: 'sk-1',
      versionId: 'ver-1',
      path: 'SKILL.md',
      content: '# Storyboard',
      mimeType: 'text/markdown',
      sizeBytes: 12,
      createdAt: '2026-12-20T00:00:00Z',
      updatedAt: '2026-12-20T00:00:00Z',
    },
  ],
}

const EMPTY_CURATION: AdminSkillCurationSnapshot = {
  revision: 1,
  roots: [],
  categories: [],
  assignments: [],
  updatedBy: 'admin',
  updatedAt: '',
}

function defaultItem(
  overrides: Partial<AdminAgentSkillDefaultItem> & { skillId: string },
): AdminAgentSkillDefaultItem {
  return {
    scope: 'global',
    versionId: '',
    sortOrder: 0,
    enabled: true,
    revision: 4,
    updatedBy: 'admin',
    updatedAt: '',
    skillName: '',
    skillStatus: 'published',
    fileCount: 1,
    totalBytes: 0,
    estimatedTokens: 0,
    dangling: false,
    ...overrides,
    skillId: overrides.skillId,
  }
}

function defaultsSnapshot(
  items: AdminAgentSkillDefaultItem[],
  overrides: Partial<AdminAgentSkillDefaultsSnapshot> = {},
): AdminAgentSkillDefaultsSnapshot {
  return {
    scope: 'global',
    revision: 4,
    items,
    totalBytes: 0,
    estimatedTokens: 0,
    danglingCount: items.filter((item) => item.dangling).length,
    updatedBy: 'admin',
    updatedAt: '',
    ...overrides,
  }
}

function makeDetail(
  skillId: string,
  body: string,
  options: {
    name?: string
    currentVersionId?: string
    versionLabel?: string
    versions?: AdminSkillVersion[]
  } = {},
): AdminSkillDetail {
  const currentVersionId = options.currentVersionId ?? 'ver-1'
  const versionLabel = options.versionLabel ?? '1.0.0'
  const versions: AdminSkillVersion[] = options.versions ?? [
    {
      id: currentVersionId,
      skillId,
      versionLabel,
      summary: '',
      createdBy: 'u-1',
      createdAt: '2026-12-20T00:00:00Z',
    },
  ]
  return {
    ...SKILL_DETAIL,
    id: skillId,
    slug: `${skillId}-slug`,
    name: options.name ?? `Skill ${skillId}`,
    currentVersionId,
    versionLabel,
    versions,
    files: [
      {
        id: `${skillId}-file`,
        skillId,
        versionId: currentVersionId,
        path: 'SKILL.md',
        content: body,
        mimeType: 'text/markdown',
        sizeBytes: body.length,
        createdAt: '2026-12-20T00:00:00Z',
        updatedAt: '2026-12-20T00:00:00Z',
      },
    ],
  }
}

async function flush(rounds = 3) {
  for (let index = 0; index < rounds; index += 1) {
    await _act(async () => {
      await new Promise<void>((resolve) => setTimeout(resolve, 0))
    })
  }
}

interface ClickTarget {
  dispatchEvent(event: unknown): boolean
}

interface Queryable {
  querySelector(selector: string): unknown
}

async function clickElement(element: unknown) {
  if (!element) throw new Error('click target not found')
  const target = element as ClickTarget
  await _act(async () => {
    target.dispatchEvent(new win.MouseEvent('click', { bubbles: true }))
  })
  await flush()
}

async function typeIntoInput(input: unknown, value: string) {
  if (!input) throw new Error('input not found')
  const target = input as { value: string; dispatchEvent(event: unknown): boolean }
  const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')?.set
  await _act(async () => {
    if (setter) setter.call(target, value)
    else target.value = value
    target.dispatchEvent(new win.Event('input', { bubbles: true }))
  })
  await flush(1)
}

async function mountCuration(ports: AdminPorts) {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  await _act(async () => {
    root.render(_createElement(SkillCurationPanel, { ports }))
  })
  await flush(2)
  return {
    host,
    async openDefaultsTab() {
      const tab = Array.from(host.querySelectorAll('button')).find(
        (button) => button.textContent?.trim() === zh['admin.skillCuration.tab.defaults'],
      )
      await clickElement(tab)
    },
    async unmount() {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

async function searchAndPick(
  host: Queryable,
  pickerName: string,
  keyword: string,
  skillId: string,
) {
  const picker = `[data-skill-picker="${pickerName}"]`
  await clickElement(host.querySelector(`${picker} [data-skill-picker-trigger]`))
  await typeIntoInput(
    host.querySelector(`${picker} [data-skill-search-input]`) as unknown as HTMLInputElement,
    keyword,
  )
  await clickElement(host.querySelector(`${picker} [data-skill-search-submit]`))
  const option = host.querySelector(`${picker} [data-skill-option][data-skill-id="${skillId}"]`)
  expect(option).not.toBeNull()
  await clickElement(option)
}

describe('Skills admin panels', () => {
  test('SkillsAdminPanel 启停携带 expectedRevision 并支持编辑跳转', async () => {
    const navigated: string[] = []
    const statusCalls: unknown[] = []
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      listSkills: async () => ({
        rows: [{ id: 'sk-1', name: '分镜助手', kind: 'marketplace', status: 'published', time: '2026-12-20T00:00:00Z', revision: 2 }],
        total: 1,
        page: 1,
      }),
      updateAdminSkillStatus: async (id, status, expectedRevision) => {
        statusCalls.push({ id, status, expectedRevision })
        return { ok: true, item: { ...SKILL_DETAIL, status, revision: 3 } }
      },
    }

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = _createRoot(host as unknown as HTMLDivElement)
    await _act(async () => {
      root.render(_createElement(SkillsAdminPanel, { ports, onNavigate: (to) => navigated.push(to) }))
    })
    await _act(async () => undefined)

    const buttons = Array.from(host.querySelectorAll('tbody button')) as unknown as HTMLButtonElement[]
    const disableBtn = buttons.find((b) => b.textContent?.trim() === zh['admin.action.disable'])!
    const editBtn = buttons.find((b) => b.textContent?.trim() === zh['admin.common.edit'])!

    await _act(async () => {
      disableBtn.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
      editBtn.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await _act(async () => undefined)

    expect(statusCalls).toEqual([{ id: 'sk-1', status: 'disabled', expectedRevision: 2 }])
    expect(navigated).toEqual(['/admin/skills/sk-1/edit'])

    await _act(async () => {
      root.unmount()
    })
    host.remove()
  })

  test('SkillEditPanel 加载详情与文件，保存元数据与包文件携带 CAS 版本', async () => {
    const metaCalls: unknown[] = []
    const fileCalls: unknown[] = []
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminSkill: async () => SKILL_DETAIL,
      readAdminSkillFiles: async () => ({
        skillId: 'sk-1',
        versionId: 'ver-1',
        versionLabel: '1.0.0',
        revision: 2,
        fileCount: 1,
        totalBytes: 12,
        files: SKILL_DETAIL.files,
      }),
      updateAdminSkill: async (id, draft) => {
        metaCalls.push({ id, draft })
        return { ok: true, detail: { ...SKILL_DETAIL, ...draft, revision: 3 } }
      },
      saveAdminSkillFiles: async (id, draft) => {
        fileCalls.push({ id, draft })
        return {
          ok: true,
          result: {
            skillId: id,
            versionId: 'ver-2',
            versionLabel: '1.0.1',
            revision: 4,
            fileCount: draft.files.length,
            totalBytes: 12,
            files: SKILL_DETAIL.files,
          },
        }
      },
    }

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = _createRoot(host as unknown as HTMLDivElement)
    await _act(async () => {
      root.render(_createElement(SkillEditPanel, { skillId: 'sk-1', ports }))
    })
    await _act(async () => undefined)

    const saveMetaBtn = Array.from(host.querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === zh['admin.skillEdit.action.saveMetadata'],
    ) as unknown as HTMLButtonElement
    const saveFilesBtn = Array.from(host.querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === zh['admin.skillEdit.action.saveFiles'],
    ) as unknown as HTMLButtonElement

    await _act(async () => {
      saveMetaBtn.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await _act(async () => undefined)
    await _act(async () => {
      saveFilesBtn.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await _act(async () => undefined)

    expect(metaCalls).toEqual([
      {
        id: 'sk-1',
        draft: {
          name: '分镜助手',
          summary: '自动生成分镜',
          tags: ['drama'],
          categoryId: 'cat-1',
          expectedRevision: 2,
        },
      },
    ])
    expect(fileCalls).toEqual([
      {
        id: 'sk-1',
        draft: {
          baseVersionId: 'ver-1',
          versionLabel: '1.0.0',
          files: [{ path: 'SKILL.md', content: '# Storyboard', mimeType: 'text/markdown' }],
        },
      },
    ])

    await _act(async () => {
      root.unmount()
    })
    host.remove()
  })

  test('SkillCurationPanel 切换 Agent 默认技能页签并展示 dangling 警告与保存', async () => {
    const curation: AdminSkillCurationSnapshot = {
      revision: 1,
      roots: [],
      categories: [],
      assignments: [],
      updatedBy: 'admin',
      updatedAt: '',
    }
    const defaults: AdminAgentSkillDefaultsSnapshot = {
      scope: 'global',
      revision: 4,
      items: [
        {
          scope: 'global',
          skillId: 'sk-gone',
          versionId: '',
          sortOrder: 0,
          enabled: true,
          revision: 4,
          updatedBy: '',
          updatedAt: '',
          skillName: 'Missing Skill',
          skillStatus: 'disabled',
          fileCount: 0,
          totalBytes: 0,
          estimatedTokens: 320,
          dangling: true,
        },
      ],
      totalBytes: 1024,
      estimatedTokens: 320,
      danglingCount: 1,
      updatedBy: 'admin',
      updatedAt: '',
    }
    const savedDefaults: unknown[] = []
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminCuration: async () => curation,
      getAgentSkillDefaults: async () => defaults,
      updateAgentSkillDefaults: async (draft) => {
        savedDefaults.push(draft)
        return { ok: true, snapshot: { ...defaults, revision: 5 } }
      },
    }

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = _createRoot(host as unknown as HTMLDivElement)
    await _act(async () => {
      root.render(_createElement(SkillCurationPanel, { ports }))
    })
    await _act(async () => undefined)

    const defaultsTab = Array.from(host.querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === zh['admin.skillCuration.tab.defaults'],
    ) as unknown as HTMLButtonElement
    await _act(async () => {
      defaultsTab.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await _act(async () => undefined)

    expect(host.textContent).toContain('320')
    expect(host.textContent).toContain('dangling')

    const saveBtn = Array.from(host.querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === zh['admin.common.save'],
    ) as unknown as HTMLButtonElement
    await _act(async () => {
      saveBtn.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await _act(async () => undefined)

    expect(savedDefaults).toEqual([
      {
        scope: 'global',
        expectedRevision: 4,
        items: [{ skillId: 'sk-gone', sortOrder: 0, enabled: true }],
      },
    ])

    await _act(async () => {
      root.unmount()
    })
    host.remove()
  })

  test('SkillCurationPanel 默认技能：listSkills 关键词搜索 → getAdminSkill 版本下拉 → 保存携带 versionId', async () => {
    const detail = makeDetail('sk-2', '# Storyboard Pro', {
      name: '分镜助手 Pro',
      currentVersionId: 'ver-2',
      versionLabel: '1.1.0',
      versions: [
        {
          id: 'ver-1',
          skillId: 'sk-2',
          versionLabel: '1.0.0',
          summary: '',
          createdBy: 'u-1',
          createdAt: '2026-12-20T00:00:00Z',
        },
        {
          id: 'ver-2',
          skillId: 'sk-2',
          versionLabel: '1.1.0',
          summary: '',
          createdBy: 'u-1',
          createdAt: '2026-12-20T00:00:00Z',
        },
      ],
    })
    const listCalls: unknown[] = []
    const detailCalls: string[] = []
    const savedDrafts: unknown[] = []
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminCuration: async () => EMPTY_CURATION,
      getAgentSkillDefaults: async () => defaultsSnapshot([], { revision: 3 }),
      listSkills: async (query) => {
        listCalls.push(query)
        return {
          rows: [
            {
              id: 'sk-2',
              name: '分镜助手 Pro',
              slug: 'storyboard-pro',
              kind: 'marketplace',
              status: 'published',
              versionLabel: '1.1.0',
              time: '2026-12-20T00:00:00Z',
              revision: 2,
            },
          ],
          total: 1,
          page: 1,
        }
      },
      getAdminSkill: async (id) => {
        detailCalls.push(id)
        return id === 'sk-2' ? detail : null
      },
      updateAgentSkillDefaults: async (draft) => {
        savedDrafts.push(draft)
        return {
          ok: true,
          snapshot: defaultsSnapshot(
            draft.items.map((item, index) =>
              defaultItem({
                skillId: item.skillId,
                versionId: item.versionId ?? '',
                sortOrder: index,
                enabled: item.enabled,
                revision: 4,
                skillName: '分镜助手 Pro',
                skillStatus: 'published',
                estimatedTokens: 6,
                totalBytes: 23,
              }),
            ),
            { revision: 4 },
          ),
        }
      },
    }

    const view = await mountCuration(ports)
    await view.openDefaultsTab()

    await clickElement(
      view.host.querySelector('[data-skill-picker="defaults"] [data-skill-picker-trigger]'),
    )
    await typeIntoInput(
      view.host.querySelector(
        '[data-skill-picker="defaults"] [data-skill-search-input]',
      ) as unknown as HTMLInputElement,
      '分镜',
    )
    await clickElement(
      view.host.querySelector('[data-skill-picker="defaults"] [data-skill-search-submit]'),
    )

    expect(listCalls).toContainEqual({ keyword: '分镜', pageSize: 20 })
    const option = view.host.querySelector(
      '[data-skill-picker="defaults"] [data-skill-option][data-skill-id="sk-2"]',
    )
    expect(option).not.toBeNull()
    expect(option?.textContent).toContain('分镜助手 Pro')
    expect(option?.textContent).toContain('storyboard-pro')
    expect(option?.textContent).toContain('1.1.0')
    expect(option?.textContent).toContain('published')
    await clickElement(option)

    expect(detailCalls).toEqual(['sk-2'])
    await clickElement(
      view.host.querySelector('[data-version-select="defaults"] [data-version-select-trigger]'),
    )
    const versionOption = view.host.querySelector(
      '[data-version-select="defaults"] [data-version-option][data-version-id="ver-2"]',
    )
    expect(versionOption).not.toBeNull()
    await clickElement(versionOption)
    expect(
      view.host.querySelector('[data-version-select="defaults"] [data-version-select-trigger]')
        ?.textContent,
    ).toContain('1.1.0')

    await clickElement(view.host.querySelector('[data-defaults-add]'))
    const row = view.host.querySelector('[data-default-row="sk-2"]')
    expect(row).not.toBeNull()
    expect(row?.getAttribute('data-default-version')).toBe('ver-2')
    expect(row?.getAttribute('data-default-body-reason')).toBe('ready')
    expect(
      row?.querySelector('[data-default-chars]')?.getAttribute('data-default-chars'),
    ).toBe(String('# Storyboard Pro'.length))
    expect(view.host.querySelector('[data-defaults-preview]')?.textContent).toContain(
      '# Storyboard Pro',
    )

    const saveBtn = Array.from(view.host.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === zh['admin.common.save'],
    ) as unknown as HTMLButtonElement
    await clickElement(saveBtn)

    expect(savedDrafts).toEqual([
      {
        scope: 'global',
        expectedRevision: 3,
        items: [{ skillId: 'sk-2', versionId: 'ver-2', sortOrder: 0, enabled: true }],
      },
    ])
    // Detail was loaded once on pick and reused from cache for draft budget.
    expect(detailCalls).toEqual(['sk-2'])
    await view.unmount()
  })

  test('SkillCurationPanel 策划分配：搜索选择真实技能并保存真实 skillId', async () => {
    const curation: AdminSkillCurationSnapshot = {
      revision: 2,
      roots: [
        { id: 'root-1', rootTag: 'drama', label: '短剧', icon: '', sortOrder: 0, enabled: true },
      ],
      categories: [
        { id: 'cat-1', rootTag: 'drama', name: '分镜', sortOrder: 0, enabled: true },
      ],
      assignments: [],
      updatedBy: 'admin',
      updatedAt: '',
    }
    const listCalls: unknown[] = []
    const detailCalls: string[] = []
    let savedCuration: unknown = null
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminCuration: async () => curation,
      listSkills: async (query) => {
        listCalls.push(query)
        return {
          rows: [
            {
              id: 'sk-9',
              name: '分镜编排',
              slug: 'storyboard-flow',
              kind: 'marketplace',
              status: 'published',
              versionLabel: '2.0.0',
              time: '2026-12-20T00:00:00Z',
              revision: 1,
            },
          ],
          total: 1,
          page: 1,
        }
      },
      getAdminSkill: async (id) => {
        detailCalls.push(id)
        return null
      },
      updateAdminCuration: async (draft) => {
        savedCuration = draft
        return {
          ok: true,
          snapshot: { ...curation, revision: 3, assignments: draft.assignments.map((a) => ({ ...a })) },
        }
      },
    }

    const view = await mountCuration(ports)
    expect(
      view.host.querySelector(
        `input[placeholder="${zh['admin.skillCuration.field.skillId']}"]`,
      ),
    ).toBeNull()
    const addAssignment = Array.from(view.host.querySelectorAll('button')).find(
      (button) =>
        button.textContent?.trim() === zh['admin.skillCuration.action.addAssignment'],
    )
    await clickElement(addAssignment)
    expect(view.host.querySelector('[data-skill-picker="assignment-0"]')).not.toBeNull()

    await searchAndPick(view.host, 'assignment-0', '分镜', 'sk-9')
    expect(listCalls).toContainEqual({ keyword: '分镜', pageSize: 20 })
    expect(
      view.host.querySelector(
        '[data-skill-picker="assignment-0"] [data-skill-picker-trigger]',
      )?.textContent,
    ).toContain('分镜编排')
    expect(detailCalls).toEqual([])

    const saveBtn = Array.from(view.host.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === zh['admin.common.save'],
    ) as unknown as HTMLButtonElement
    await clickElement(saveBtn)
    expect(savedCuration).toEqual({
      expectedRevision: 2,
      roots: [
        { id: 'root-1', rootTag: 'drama', label: '短剧', icon: '', sortOrder: 0, enabled: true },
      ],
      categories: [
        { id: 'cat-1', rootTag: 'drama', name: '分镜', sortOrder: 0, enabled: true },
      ],
      assignments: [{ skillId: 'sk-9', rootTag: '', categoryId: '' }],
    })
    await view.unmount()
  })

  test('SkillCurationPanel 预算：仅按启用项统计，超 16000 字符告警且合成预览为 helper 裁剪结果', async () => {
    const bodyA = 'A'.repeat(9000)
    const bodyB = 'B'.repeat(8000)
    const bodyOff = 'C'.repeat(30000)
    const items = [
      defaultItem({
        skillId: 'sk-big-a',
        versionId: 'ver-1',
        sortOrder: 0,
        skillName: 'Big A',
        estimatedTokens: 100,
      }),
      defaultItem({
        skillId: 'sk-big-b',
        versionId: 'ver-1',
        sortOrder: 1,
        skillName: 'Big B',
        estimatedTokens: 200,
      }),
      defaultItem({
        skillId: 'sk-off',
        versionId: 'ver-1',
        sortOrder: 2,
        skillName: 'Off C',
        estimatedTokens: 999,
        enabled: false,
      }),
    ]
    const snap = defaultsSnapshot(items, { revision: 5, estimatedTokens: 300 })
    const details: Record<string, AdminSkillDetail> = {
      'sk-big-a': makeDetail('sk-big-a', bodyA, { name: 'Big A' }),
      'sk-big-b': makeDetail('sk-big-b', bodyB, { name: 'Big B' }),
      'sk-off': makeDetail('sk-off', bodyOff, { name: 'Off C' }),
    }
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminCuration: async () => EMPTY_CURATION,
      getAgentSkillDefaults: async () => snap,
      getAdminSkill: async (id) => details[id] ?? null,
      updateAgentSkillDefaults: async () => ({ ok: true, snapshot: snap }),
    }

    const view = await mountCuration(ports)
    await view.openDefaultsTab()
    await flush(3)

    const budget = view.host.querySelector('[data-defaults-budget]')
    expect(budget).not.toBeNull()
    expect(budget?.getAttribute('data-budget-total-chars')).toBe('17000')
    expect(budget?.getAttribute('data-budget-total-tokens')).toBe('300')
    expect(budget?.getAttribute('data-budget-limit')).toBe('16000')
    expect(budget?.getAttribute('data-budget-exceeded')).toBe('true')
    expect(budget?.getAttribute('data-budget-missing')).toBe('0')
    expect(budget?.getAttribute('data-budget-incomplete')).toBe('false')
    expect(budget?.querySelector('[data-budget-warning]')).not.toBeNull()
    expect(budget?.querySelector('[data-budget-incomplete-notice]')).toBeNull()

    const preview = budget?.querySelector('[data-defaults-preview]')?.textContent ?? ''
    const expected = buildSkillPromptBudget([
      {
        id: 'sk-big-a',
        name: 'Big A',
        version: '1.0.0',
        instructions: bodyA,
        estimatedTokens: 100,
      },
      {
        id: 'sk-big-b',
        name: 'Big B',
        version: '1.0.0',
        instructions: bodyB,
        estimatedTokens: 200,
      },
    ])
    expect(expected.exceeded).toBe(true)
    expect(expected.previewTruncated).toBe(true)
    expect(preview.length).toBe(SKILL_PROMPT_CHAR_LIMIT)
    expect(preview).toBe(expected.preview)
    expect(preview).not.toContain('[sk-off]')
    expect(budget?.querySelector('[data-preview-truncated]')).not.toBeNull()

    // Disabled item: own row still shows its char count, but it is excluded from budget/preview.
    const offRow = view.host.querySelector('[data-default-row="sk-off"]')
    expect(offRow?.getAttribute('data-default-enabled')).toBe('false')
    expect(
      offRow?.querySelector('[data-default-chars]')?.getAttribute('data-default-chars'),
    ).toBe('30000')
    expect(
      view.host
        .querySelector('[data-default-row="sk-big-a"] [data-default-chars]')
        ?.getAttribute('data-default-chars'),
    ).toBe('9000')
    await view.unmount()
  })

  test('SkillCurationPanel 预算：历史版本不伪造正文/字符，详情缺失标记未加载完整，改选当前版本后恢复', async () => {
    const currentBody = '# CURRENT BODY ONLY'
    const items = [
      defaultItem({
        skillId: 'sk-old',
        versionId: 'ver-old',
        sortOrder: 0,
        skillName: 'History Skill',
        estimatedTokens: 70,
      }),
      defaultItem({
        skillId: 'sk-miss',
        sortOrder: 1,
        skillName: 'Missing Detail',
        estimatedTokens: 30,
      }),
      defaultItem({
        skillId: 'sk-boom',
        sortOrder: 2,
        skillName: 'Broken Detail',
        estimatedTokens: 50,
      }),
    ]
    const snap = defaultsSnapshot(items, { revision: 6, estimatedTokens: 150 })
    const detail = makeDetail('sk-old', currentBody, {
      name: 'History Skill',
      currentVersionId: 'ver-new',
      versionLabel: '2.0.0',
      versions: [
        {
          id: 'ver-old',
          skillId: 'sk-old',
          versionLabel: '1.0.0',
          summary: '',
          createdBy: 'u-1',
          createdAt: '2026-12-20T00:00:00Z',
        },
        {
          id: 'ver-new',
          skillId: 'sk-old',
          versionLabel: '2.0.0',
          summary: '',
          createdBy: 'u-1',
          createdAt: '2026-12-20T00:00:00Z',
        },
      ],
    })
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminCuration: async () => EMPTY_CURATION,
      getAgentSkillDefaults: async () => snap,
      getAdminSkill: async (id) => {
        if (id === 'sk-old') return detail
        if (id === 'sk-miss') return null
        throw new Error('detail request failed')
      },
    }

    const view = await mountCuration(ports)
    await view.openDefaultsTab()
    await flush(3)

    const oldRow = view.host.querySelector('[data-default-row="sk-old"]')
    expect(oldRow?.getAttribute('data-default-body-reason')).toBe('historical-version')
    expect(oldRow?.getAttribute('data-default-tokens')).toBe('70')
    expect(
      oldRow?.querySelector('[data-default-chars]')?.getAttribute('data-default-chars'),
    ).toBe('unknown')
    expect(oldRow?.querySelector('[data-version-select-trigger]')?.textContent).toContain(
      '1.0.0',
    )

    const missRow = view.host.querySelector('[data-default-row="sk-miss"]')
    const boomRow = view.host.querySelector('[data-default-row="sk-boom"]')
    expect(missRow?.getAttribute('data-default-body-reason')).toBe('missing-detail')
    expect(boomRow?.getAttribute('data-default-body-reason')).toBe('missing-detail')
    expect(
      missRow?.querySelector('[data-default-chars]')?.getAttribute('data-default-chars'),
    ).toBe('unknown')
    expect(missRow?.getAttribute('data-default-tokens')).toBe('30')
    expect(boomRow?.getAttribute('data-default-tokens')).toBe('50')

    const budget = view.host.querySelector('[data-defaults-budget]')
    expect(budget?.getAttribute('data-budget-total-chars')).toBe('0')
    expect(budget?.getAttribute('data-budget-total-tokens')).toBe('150')
    expect(budget?.getAttribute('data-budget-missing')).toBe('3')
    expect(budget?.getAttribute('data-budget-incomplete')).toBe('true')
    expect(budget?.getAttribute('data-budget-exceeded')).toBe('false')
    expect(budget?.querySelector('[data-budget-warning]')).toBeNull()
    expect(budget?.querySelector('[data-budget-incomplete-notice]')).not.toBeNull()
    expect(view.host.querySelector('[data-defaults-preview]')).toBeNull()
    expect(view.host.querySelector('[data-defaults-preview-empty]')).not.toBeNull()
    expect(view.host.textContent).not.toContain('CURRENT BODY ONLY')

    // Switching the historical pin to the current version makes the real body usable.
    await clickElement(oldRow?.querySelector('[data-version-select-trigger]'))
    await clickElement(
      oldRow?.querySelector('[data-version-option][data-version-id="ver-new"]'),
    )
    const switchedRow = view.host.querySelector('[data-default-row="sk-old"]')
    expect(switchedRow?.getAttribute('data-default-version')).toBe('ver-new')
    expect(switchedRow?.getAttribute('data-default-body-reason')).toBe('ready')
    expect(
      switchedRow?.querySelector('[data-default-chars]')?.getAttribute('data-default-chars'),
    ).toBe(String(currentBody.length))
    expect(view.host.querySelector('[data-defaults-preview]')?.textContent).toContain(
      'CURRENT BODY ONLY',
    )
    expect(
      view.host.querySelector('[data-defaults-budget]')?.getAttribute('data-budget-total-chars'),
    ).toBe(String(currentBody.length))
    expect(
      view.host.querySelector('[data-defaults-budget]')?.getAttribute('data-budget-missing'),
    ).toBe('2')
    await view.unmount()
  })

  test('SkillCurationPanel 默认技能：搜索加载/无结果/失败重试与草稿删除保持可用', async () => {
    const row = {
      id: 'sk-slow',
      name: '慢速技能',
      slug: 'slow-skill',
      kind: 'marketplace',
      status: 'published',
      versionLabel: '1.0.0',
      time: '',
      revision: 1,
    }
    let releaseSlow: (() => void) | null = null
    let failBoom = true
    const listCalls: unknown[] = []
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminCuration: async () => EMPTY_CURATION,
      getAgentSkillDefaults: async () =>
        defaultsSnapshot(
          [
            defaultItem({
              skillId: 'sk-keep',
              sortOrder: 0,
              skillName: 'Keep Me',
              dangling: true,
            }),
          ],
          { revision: 7 },
        ),
      listSkills: async (query) => {
        listCalls.push(query)
        if (query?.keyword === 'slow') {
          await new Promise<void>((resolve) => {
            releaseSlow = resolve
          })
          return { rows: [row], total: 1, page: 1 }
        }
        if (query?.keyword === 'none') return { rows: [], total: 0, page: 1 }
        if (query?.keyword === 'boom') {
          if (failBoom) {
            failBoom = false
            throw new Error('search failed')
          }
          return { rows: [row], total: 1, page: 1 }
        }
        return { rows: [row], total: 1, page: 1 }
      },
      getAdminSkill: async () => null,
    }

    const view = await mountCuration(ports)
    await view.openDefaultsTab()
    expect(view.host.querySelector('[data-default-row="sk-keep"]')).not.toBeNull()

    await clickElement(
      view.host.querySelector('[data-skill-picker="defaults"] [data-skill-picker-trigger]'),
    )
    const searchInput = view.host.querySelector(
      '[data-skill-picker="defaults"] [data-skill-search-input]',
    ) as unknown as HTMLInputElement
    const submit = view.host.querySelector(
      '[data-skill-picker="defaults"] [data-skill-search-submit]',
    )

    await typeIntoInput(searchInput, 'slow')
    await clickElement(submit)
    expect(
      view.host.querySelector('[data-skill-picker="defaults"] [data-skill-search-loading]'),
    ).not.toBeNull()
    const release = releaseSlow as unknown as (() => void) | null
    if (release) release()
    await flush(3)
    expect(
      view.host.querySelector(
        '[data-skill-picker="defaults"] [data-skill-option][data-skill-id="sk-slow"]',
      ),
    ).not.toBeNull()

    await typeIntoInput(searchInput, 'none')
    await clickElement(submit)
    expect(
      view.host.querySelector('[data-skill-picker="defaults"] [data-skill-search-empty]'),
    ).not.toBeNull()

    await typeIntoInput(searchInput, 'boom')
    await clickElement(submit)
    expect(
      view.host.querySelector('[data-skill-picker="defaults"] [data-skill-search-failed]'),
    ).not.toBeNull()
    await clickElement(
      view.host.querySelector('[data-skill-picker="defaults"] [data-skill-search-retry]'),
    )
    await clickElement(
      view.host.querySelector(
        '[data-skill-picker="defaults"] [data-skill-option][data-skill-id="sk-slow"]',
      ),
    )
    expect(
      view.host.querySelector('[data-defaults-version-failed]'),
    ).not.toBeNull()
    expect(
      (view.host.querySelector('[data-defaults-add]') as unknown as HTMLButtonElement).disabled,
    ).toBe(true)
    expect(listCalls).toContainEqual({ keyword: 'slow', pageSize: 20 })
    expect(listCalls).toContainEqual({ keyword: 'none', pageSize: 20 })
    expect(listCalls).toContainEqual({ keyword: 'boom', pageSize: 20 })

    // Existing draft row remains removable even while the composer is incomplete.
    const deleteBtn = Array.from(
      view.host.querySelectorAll('[data-default-row="sk-keep"] button'),
    ).find((button) => button.textContent?.trim() === zh['admin.common.delete'])
    await clickElement(deleteBtn)
    expect(view.host.querySelector('[data-default-row="sk-keep"]')).toBeNull()
    await view.unmount()
  })

  test('SkillCurationPanel 默认技能：versions 为空时回退 currentVersionId/versionLabel', async () => {
    const fallbackDetail = makeDetail('sk-fallback', '# Fallback Body', {
      name: '回退技能',
      currentVersionId: 'ver-fallback',
      versionLabel: '3.1.0',
      versions: [],
    })
    const saved: unknown[] = []
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminCuration: async () => EMPTY_CURATION,
      getAgentSkillDefaults: async () => defaultsSnapshot([], { revision: 8 }),
      listSkills: async () => ({
        rows: [
          {
            id: 'sk-fallback',
            name: '回退技能',
            slug: 'fallback',
            kind: 'system',
            status: 'published',
            versionLabel: '3.1.0',
            time: '',
            revision: 1,
          },
        ],
        total: 1,
        page: 1,
      }),
      getAdminSkill: async (id) => (id === 'sk-fallback' ? fallbackDetail : null),
      updateAgentSkillDefaults: async (draft) => {
        saved.push(draft)
        return {
          ok: true,
          snapshot: defaultsSnapshot(
            [
              defaultItem({
                skillId: 'sk-fallback',
                versionId: 'ver-fallback',
                revision: 9,
                skillName: '回退技能',
              }),
            ],
            { revision: 9 },
          ),
        }
      },
    }

    const view = await mountCuration(ports)
    await view.openDefaultsTab()
    await searchAndPick(view.host, 'defaults', '回退', 'sk-fallback')

    const versionTrigger = view.host.querySelector(
      '[data-version-select="defaults"] [data-version-select-trigger]',
    )
    expect(versionTrigger?.textContent).toContain('3.1.0')
    await clickElement(versionTrigger)
    const versionOption = view.host.querySelector(
      '[data-version-select="defaults"] [data-version-option][data-version-id="ver-fallback"]',
    )
    expect(versionOption?.textContent).toContain('3.1.0')
    await clickElement(versionOption)

    await clickElement(view.host.querySelector('[data-defaults-add]'))
    const row = view.host.querySelector('[data-default-row="sk-fallback"]')
    expect(row?.getAttribute('data-default-version')).toBe('ver-fallback')
    expect(
      row?.querySelector('[data-default-chars]')?.getAttribute('data-default-chars'),
    ).toBe(String('# Fallback Body'.length))

    const saveBtn = Array.from(view.host.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === zh['admin.common.save'],
    )
    await clickElement(saveBtn)
    expect(saved).toEqual([
      {
        scope: 'global',
        expectedRevision: 8,
        items: [{ skillId: 'sk-fallback', versionId: 'ver-fallback', sortOrder: 0, enabled: true }],
      },
    ])
    await view.unmount()
  })

  test('SkillCurationPanel 预算：重新读取正文可从详情失败恢复', async () => {
    const recovered = makeDetail('sk-retry', 'recovered body', { name: 'Retry Skill' })
    let failFirst = true
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminCuration: async () => EMPTY_CURATION,
      getAgentSkillDefaults: async () =>
        defaultsSnapshot(
          [
            defaultItem({
              skillId: 'sk-retry',
              versionId: 'ver-1',
              skillName: 'Retry Skill',
              estimatedTokens: 5,
            }),
          ],
          { revision: 9 },
        ),
      getAdminSkill: async (id) => {
        if (id !== 'sk-retry') return null
        if (failFirst) {
          failFirst = false
          throw new Error('detail endpoint down')
        }
        return recovered
      },
    }

    const view = await mountCuration(ports)
    await view.openDefaultsTab()
    await flush(3)
    expect(
      view.host
        .querySelector('[data-default-row="sk-retry"]')
        ?.getAttribute('data-default-body-reason'),
    ).toBe('missing-detail')
    expect(view.host.querySelector('[data-budget-retry]')).not.toBeNull()

    await clickElement(view.host.querySelector('[data-budget-retry]'))
    const row = view.host.querySelector('[data-default-row="sk-retry"]')
    expect(row?.getAttribute('data-default-body-reason')).toBe('ready')
    expect(
      row?.querySelector('[data-default-chars]')?.getAttribute('data-default-chars'),
    ).toBe(String('recovered body'.length))
    expect(
      view.host.querySelector('[data-defaults-budget]')?.getAttribute('data-budget-incomplete'),
    ).toBe('false')
    expect(view.host.querySelector('[data-defaults-preview]')?.textContent).toContain(
      'recovered body',
    )
    await view.unmount()
  })
})
