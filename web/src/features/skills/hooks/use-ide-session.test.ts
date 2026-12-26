import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { SkillPackageFile } from '../model/types'
import type { SkillsPorts } from '../model/ports'
import { applySaveSuccess } from './use-ide-session'

function file(path: string, content: string): SkillPackageFile {
  return {
    path,
    content,
    language: 'markdown',
    sizeBytes: new TextEncoder().encode(content).byteLength,
    modifiedAt: 1,
  }
}

describe('applySaveSuccess', () => {
  test('无飞行期修改时清空 dirty 与 structDirty 并更新基线', () => {
    const submitted = [file('SKILL.md', 'v2')]
    const next = applySaveSuccess(
      {
        serverFiles: [file('SKILL.md', 'v1')],
        draftFiles: [file('SKILL.md', 'v1')],
        dirty: { 'SKILL.md': 'v2' },
        structDirty: true,
      },
      submitted,
      { 'SKILL.md': 'v2' },
    )
    expect(next.serverFiles[0]?.content).toBe('v2')
    expect(next.draftFiles[0]?.content).toBe('v2')
    expect(next.dirty).toEqual({})
    expect(next.structDirty).toBe(false)
  })

  test('保留保存飞行期的新增按键修改、新增文件、重命名与删除', () => {
    const submitted = [file('SKILL.md', 'v2'), file('old.md', 'old-v1')]
    const current = {
      serverFiles: [file('SKILL.md', 'v1'), file('old.md', 'old-v1')],
      draftFiles: [file('SKILL.md', 'v1'), file('renamed.md', 'old-v1'), file('new.md', '')],
      dirty: {
        'SKILL.md': 'v3-in-flight',
        'renamed.md': 'old-v2-in-flight',
        'new.md': 'draft',
      },
      structDirty: true,
    }
    const next = applySaveSuccess(current, submitted, { 'SKILL.md': 'v2' })
    expect(next.draftFiles.map((f) => f.path)).toEqual(['SKILL.md', 'renamed.md', 'new.md'])
    expect(next.draftFiles[0]?.content).toBe('v2')
    expect(next.dirty).toEqual({
      'SKILL.md': 'v3-in-flight',
      'renamed.md': 'old-v2-in-flight',
      'new.md': 'draft',
    })
    expect(next.structDirty).toBe(true)
  })
})

describe('useIdeSession 并发与原子快照回归', () => {
  test('readSkillFiles 快照版本不被并发 getSkillDetail 覆盖，普通保存进入 submitting 并拒绝重复提交', async () => {
    const win = new Window({ url: 'http://localhost:5274/skills/s1/edit' })
    const scope = globalThis as Record<string, unknown>
    const prev = {
      window: scope.window,
      document: scope.document,
      navigator: scope.navigator,
      IS_REACT_ACT_ENVIRONMENT: scope.IS_REACT_ACT_ENVIRONMENT,
    }
    scope.window = win
    scope.document = win.document
    scope.navigator = win.navigator
    scope.IS_REACT_ACT_ENVIRONMENT = true

    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { useIdeSession } = await import('./use-ide-session')

    let resolveSave: ((val: { revision: string; conflict: boolean } | null) => void) | null = null
    const saveCalls: Array<{ baseVersionId: string; files: SkillPackageFile[] }> = []

    const ports: SkillsPorts = {
      available: true,
      accountScope: 'user-1',
      listSkills: async () => ({
        items: [],
        total: 0,
        counts: { public: 0, mine: 0, created: 0, favorites: 0 },
      }),
      getSkillDetail: async () => ({
        id: 's1',
        name: 'Demo',
        author: 'user-1',
        category: '',
        libraryCategoryId: '',
        summary: '',
        description: '',
        kind: 'user',
        status: 'published',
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
      }),
      installSkill: async () => null,
      installSkillZip: async () => null,
      updateSkill: async () => false,
      updateSkillStatus: async () => ({ status: 'draft', revision: 1 }),
      deleteSkill: async () => undefined,
      toggleFavorite: async (_id, fav) => fav,
      toggleAdded: async (_id, added) => added,
      setLibraryCategory: async (_id, cat) => ({ libraryCategoryId: cat }),
      listCategories: async () => [],
      createCategory: async (name) => ({ id: 'c', name, scope: 'personal', count: 0 }),
      deleteCategory: async () => undefined,
      readSkillFiles: async () => ({
        versionId: 'ver-snapshot-42',
        files: [file('SKILL.md', 'initial')],
      }),
      readSkillVersionFiles: async () => ({
        versionId: 'ver-snapshot-41',
        files: [],
      }),
      saveSkillFiles: async (_id, files, baseVersionId) => {
        saveCalls.push({ baseVersionId, files })
        return await new Promise((resolve) => {
          resolveSave = resolve
        })
      },
    }

    let latest: ReturnType<typeof useIdeSession> | null = null
    function Harness() {
      latest = useIdeSession(ports, 's1')
      return null
    }

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })
      await act(async () => {
        await Promise.resolve()
      })
      expect(latest!.files[0]?.path).toBe('SKILL.md')

      act(() => {
        latest!.updateContent('SKILL.md', 'v2')
      })

      let firstPromise!: Promise<boolean>
      let secondResult!: boolean
      await act(async () => {
        firstPromise = latest!.save()
        secondResult = await latest!.save()
      })

      expect(secondResult).toBe(false)
      expect(saveCalls).toHaveLength(1)
      expect(saveCalls[0]?.baseVersionId).toBe('ver-snapshot-42')
      expect(latest!.conflict.status).toBe('submitting')

      // 飞行期间继续编辑
      act(() => {
        latest!.updateContent('SKILL.md', 'v3-while-saving')
      })

      await act(async () => {
        resolveSave!({ revision: 'ver-snapshot-43', conflict: false })
        expect(await firstPromise).toBe(true)
      })

      expect(latest!.conflict.status).toBe('idle')
      expect(latest!.dirty['SKILL.md']).toBe('v3-while-saving')
      expect(latest!.activeContent).toBe('v3-while-saving')
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
      scope.window = prev.window
      scope.document = prev.document
      scope.navigator = prev.navigator
      scope.IS_REACT_ACT_ENVIRONMENT = prev.IS_REACT_ACT_ENVIRONMENT
    }
  })
})
