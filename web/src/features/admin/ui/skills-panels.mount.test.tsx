import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AdminPorts } from '../model/ports'
import type {
  AdminAgentSkillDefaultsSnapshot,
  AdminSkillCurationSnapshot,
  AdminSkillDetail,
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
})
