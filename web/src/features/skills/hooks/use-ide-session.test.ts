import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { SkillFilesSnapshot, SkillsPorts } from '../model/ports'
import type { SkillItem, SkillPackageFile, SkillVersionSummary } from '../model/types'
import type { IdeSession } from './use-ide-session'
import { applySaveSuccess } from './use-ide-session'

const win = new Window({ url: 'http://localhost:5274/skills/s1/edit' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.IS_REACT_ACT_ENVIRONMENT = true

function file(path: string, content: string): SkillPackageFile {
  return {
    path,
    content,
    language: 'markdown',
    sizeBytes: new TextEncoder().encode(content).byteLength,
    modifiedAt: 1,
  }
}

const V3_CURRENT: SkillVersionSummary = {
  id: 'ver-3',
  versionLabel: 'v3',
  summary: 'current snapshot',
  createdAt: 3000,
}
const V2: SkillVersionSummary = {
  id: 'ver-2',
  versionLabel: 'v2',
  summary: 'previous snapshot',
  createdAt: 2000,
}
const V1: SkillVersionSummary = {
  id: 'ver-1',
  versionLabel: 'v1',
  summary: 'first snapshot',
  createdAt: 1000,
}
const V4: SkillVersionSummary = {
  id: 'ver-4',
  versionLabel: 'v4',
  summary: 'rollback snapshot',
  createdAt: 4000,
}

const CURRENT_FILES = [file('SKILL.md', 'current content')]
const V2_FILES = [file('SKILL.md', 'history v2'), file('refs/guide.md', 'guide v2')]
const V1_FILES = [file('SKILL.md', 'history v1')]

function makeDetail(overrides: Partial<SkillItem> = {}): SkillItem {
  return {
    id: 's1',
    name: 'Demo Skill',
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
    versions: [V3_CURRENT, V2, V1],
    createdAt: 0,
    updatedAt: 0,
    files: [],
    ...overrides,
  }
}

interface Deferred<T> {
  promise: Promise<T>
  resolve: (value: T | PromiseLike<T>) => void
  reject: (reason?: unknown) => void
}

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T | PromiseLike<T>) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

interface PortsSetup {
  snapshot?: SkillFilesSnapshot
  detail?: SkillItem | null
  readSkillFiles?: () => Promise<SkillFilesSnapshot>
  getSkillDetail?: () => Promise<SkillItem | null>
  readVersionFiles?: (versionId: string) => Promise<SkillFilesSnapshot>
  saveSkillFiles?: (
    skillId: string,
    files: SkillPackageFile[],
    baseVersionId: string,
  ) => Promise<{ revision: string; conflict: boolean } | null>
}

const DEFAULT_VERSION_FILES: Record<string, SkillPackageFile[]> = {
  'ver-3': CURRENT_FILES,
  'ver-2': V2_FILES,
  'ver-1': V1_FILES,
}

function buildPorts(setup: PortsSetup = {}) {
  const calls = {
    readSkillFiles: 0,
    getSkillDetail: 0,
    readVersionFiles: [] as Array<{ skillId: string; versionId: string }>,
    saveFiles: [] as Array<{ skillId: string; files: SkillPackageFile[]; baseVersionId: string }>,
  }
  const ports: SkillsPorts = {
    available: true,
    accountScope: 'user-1',
    listSkills: async () => ({
      items: [],
      total: 0,
      counts: { public: 0, mine: 0, created: 0, favorites: 0 },
    }),
    getSkillDetail: async () => {
      calls.getSkillDetail += 1
      if (setup.getSkillDetail) return setup.getSkillDetail()
      return setup.detail !== undefined ? setup.detail : makeDetail()
    },
    installSkill: async () => null,
    installSkillZip: async () => null,
    inspectSkillZipBundle: async () => ({ items: [] }),
    installSkillZipBundle: async () => ({ items: [], succeeded: 0, failed: 0 }),
    updateSkill: async () => false,
    updateSkillStatus: async () => ({ status: 'draft', revision: 1 }),
    deleteSkill: async () => undefined,
    toggleFavorite: async (_id, fav) => fav,
    toggleAdded: async (_id, added) => added,
    setLibraryCategory: async (_id, cat) => ({ libraryCategoryId: cat }),
    listCategories: async () => [],
    createCategory: async (name) => ({ id: 'c', name, scope: 'personal', count: 0 }),
    deleteCategory: async () => undefined,
    readSkillFiles: async () => {
      calls.readSkillFiles += 1
      if (setup.readSkillFiles) return setup.readSkillFiles()
      return setup.snapshot ?? { versionId: 'ver-3', files: CURRENT_FILES }
    },
    readSkillVersionFiles: async (skillId, versionId) => {
      calls.readVersionFiles.push({ skillId, versionId })
      if (setup.readVersionFiles) return setup.readVersionFiles(versionId)
      return { versionId, files: DEFAULT_VERSION_FILES[versionId] ?? [] }
    },
    saveSkillFiles: async (skillId, files, baseVersionId) => {
      calls.saveFiles.push({ skillId, files, baseVersionId })
      if (setup.saveSkillFiles) return setup.saveSkillFiles(skillId, files, baseVersionId)
      return { revision: 'ver-new', conflict: false }
    },
  }
  return { ports, calls }
}

interface PendingRead {
  versionId: string
  deferred: Deferred<SkillFilesSnapshot>
}

function deferredVersionReads() {
  const pending: PendingRead[] = []
  const readVersionFiles = (versionId: string): Promise<SkillFilesSnapshot> => {
    const d = deferred<SkillFilesSnapshot>()
    pending.push({ versionId, deferred: d })
    return d.promise
  }
  return { pending, readVersionFiles }
}

async function renderSession(ports: SkillsPorts, skillId = 's1') {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { useIdeSession } = await import('./use-ide-session')
  let latest: IdeSession | null = null
  function Harness() {
    latest = useIdeSession(ports, skillId)
    return null
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  let mounted = true
  const flush = async (times = 3) => {
    for (let i = 0; i < times; i += 1) {
      await act(async () => {
        await Promise.resolve()
      })
    }
  }
  await act(async () => {
    root.render(createElement(Harness))
  })
  await flush()
  return {
    act,
    flush,
    get ide(): IdeSession {
      if (latest === null) throw new Error('session not mounted')
      return latest
    },
    async unmount() {
      if (!mounted) return
      mounted = false
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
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
    let resolveSave: ((val: { revision: string; conflict: boolean } | null) => void) | null = null
    const { ports, calls } = buildPorts({
      saveSkillFiles: async () => {
        return await new Promise((resolve) => {
          resolveSave = resolve
        })
      },
    })

    const view = await renderSession(ports)
    try {
      expect(view.ide.files[0]?.path).toBe('SKILL.md')

      view.act(() => {
        view.ide.updateContent('SKILL.md', 'v2')
      })

      let firstPromise!: Promise<boolean>
      let secondResult!: boolean
      await view.act(async () => {
        firstPromise = view.ide.save()
        secondResult = await view.ide.save()
      })

      expect(secondResult).toBe(false)
      expect(calls.saveFiles).toHaveLength(1)
      expect(calls.saveFiles[0]?.baseVersionId).toBe('ver-3')
      expect(view.ide.conflict.status).toBe('submitting')

      // 飞行期间继续编辑
      view.act(() => {
        view.ide.updateContent('SKILL.md', 'v3-while-saving')
      })

      await view.act(async () => {
        resolveSave!({ revision: 'ver-snapshot-43', conflict: false })
        expect(await firstPromise).toBe(true)
      })

      expect(view.ide.conflict.status).toBe('idle')
      expect(view.ide.dirty['SKILL.md']).toBe('v3-while-saving')
      expect(view.ide.activeContent).toBe('v3-while-saving')
    } finally {
      await view.unmount()
    }
  })
})

describe('useIdeSession 历史版本预览与回滚', () => {
  test('预览历史版本只读、调用 readSkillVersionFiles 且不改写当前基线', async () => {
    const { ports, calls } = buildPorts()
    const view = await renderSession(ports)
    try {
      expect(view.ide.versions.map((v) => v.id)).toEqual(['ver-3', 'ver-2', 'ver-1'])
      expect(view.ide.currentVersionId).toBe('ver-3')
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.previewVersion).toBeNull()
      expect(view.ide.readonly).toBe(false)
      expect(view.ide.activeContent).toBe('current content')

      await view.act(async () => {
        view.ide.selectVersion('ver-2')
      })
      await view.flush()

      expect(calls.readVersionFiles).toEqual([{ skillId: 's1', versionId: 'ver-2' }])
      expect(view.ide.previewing).toBe(true)
      expect(view.ide.previewVersionId).toBe('ver-2')
      expect(view.ide.previewVersion?.versionLabel).toBe('v2')
      expect(view.ide.files.map((f) => f.path)).toEqual(['SKILL.md', 'refs/guide.md'])
      expect(view.ide.activeContent).toBe('history v2')
      expect(view.ide.readonly).toBe(true)
      expect(view.ide.dirtyCount).toBe(0)
      expect(view.ide.currentVersionId).toBe('ver-3')
      expect(view.ide.loading).toBe(false)

      // 预览态下所有写操作拒绝：编辑 / 新建 / 重命名 / 删除 / 保存。
      view.act(() => {
        view.ide.updateContent('SKILL.md', 'should not apply')
        expect(view.ide.createFile('blocked.md')).toBe(false)
        expect(view.ide.renameFile('SKILL.md', 'renamed.md')).toBe(false)
        expect(view.ide.deleteFile('refs/guide.md')).toBe(false)
      })
      expect(view.ide.dirtyCount).toBe(0)
      expect(view.ide.activeContent).toBe('history v2')
      let saved = true
      await view.act(async () => {
        saved = await view.ide.save()
      })
      expect(saved).toBe(false)
      expect(calls.saveFiles).toHaveLength(0)

      // 历史快照内的多文件切换仍是只读预览。
      view.act(() => view.ide.openFile('refs/guide.md'))
      expect(view.ide.activePath).toBe('refs/guide.md')
      expect(view.ide.activeContent).toBe('guide v2')

      view.act(() => view.ide.backToCurrent())
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.previewVersionId).toBeNull()
      expect(view.ide.activePath).toBe('SKILL.md')
      expect(view.ide.activeContent).toBe('current content')
      expect(view.ide.readonly).toBe(false)

      // 返回当前后的保存必须沿用 readSkillFiles 的当前基线，而非历史快照版本号。
      view.act(() => view.ide.updateContent('SKILL.md', 'edited current'))
      await view.act(async () => {
        saved = await view.ide.save()
      })
      expect(saved).toBe(true)
      expect(calls.saveFiles).toHaveLength(1)
      expect(calls.saveFiles[0]?.baseVersionId).toBe('ver-3')
      expect(calls.saveFiles[0]?.files.find((f) => f.path === 'SKILL.md')?.content).toBe('edited current')
      expect(calls.readSkillFiles).toBe(1)
    } finally {
      await view.unmount()
    }
  })

  test('过期预览响应被忽略：最新请求胜出，返回当前 / 卸载后迟到响应不生效', async () => {
    const { pending, readVersionFiles } = deferredVersionReads()
    const { ports, calls } = buildPorts({ readVersionFiles })
    const view = await renderSession(ports)
    try {
      view.act(() => view.ide.selectVersion('ver-2'))
      view.act(() => view.ide.selectVersion('ver-1'))
      expect(calls.readVersionFiles.map((c) => c.versionId)).toEqual(['ver-2', 'ver-1'])
      expect(view.ide.versionLoading).toBe(true)
      expect(view.ide.loadingVersionId).toBe('ver-1')

      // 最新请求先返回：进入 ver-1 预览。
      await view.act(async () => {
        pending[1]!.deferred.resolve({ versionId: 'ver-1', files: V1_FILES })
      })
      await view.flush()
      expect(view.ide.previewVersionId).toBe('ver-1')
      expect(view.ide.activeContent).toBe('history v1')
      expect(view.ide.versionLoading).toBe(false)

      // 更早的请求随后返回：必须被丢弃，不能覆盖最新预览。
      await view.act(async () => {
        pending[0]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      })
      await view.flush()
      expect(view.ide.previewVersionId).toBe('ver-1')
      expect(view.ide.activeContent).toBe('history v1')
      expect(view.ide.versionError).toBeNull()
      expect(view.ide.versionLoading).toBe(false)

      // 旧请求先返回但已有更新请求在途：旧响应被丢弃，仍等待最新请求。
      view.act(() => view.ide.backToCurrent())
      view.act(() => view.ide.selectVersion('ver-2'))
      view.act(() => view.ide.selectVersion('ver-1'))
      expect(pending).toHaveLength(4)
      await view.act(async () => {
        pending[2]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      })
      await view.flush()
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.versionLoading).toBe(true)
      expect(view.ide.loadingVersionId).toBe('ver-1')

      await view.act(async () => {
        pending[3]!.deferred.resolve({ versionId: 'ver-1', files: V1_FILES })
      })
      await view.flush()
      expect(view.ide.previewVersionId).toBe('ver-1')
      expect(view.ide.activeContent).toBe('history v1')

      // 返回当前会作废在途预览请求。
      view.act(() => view.ide.backToCurrent())
      view.act(() => view.ide.selectVersion('ver-2'))
      expect(pending).toHaveLength(5)
      view.act(() => view.ide.backToCurrent())
      expect(view.ide.versionLoading).toBe(false)
      await view.act(async () => {
        pending[4]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      })
      await view.flush()
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.activeContent).toBe('current content')
    } finally {
      await view.unmount()
    }

    // 卸载后的迟到预览响应不产生副作用。
    const late = deferredVersionReads()
    const second = buildPorts({ readVersionFiles: late.readVersionFiles })
    const secondView = await renderSession(second.ports)
    try {
      secondView.act(() => secondView.ide.selectVersion('ver-2'))
      await secondView.unmount()
      await late.pending[0]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      await Promise.resolve()
      await Promise.resolve()
    } finally {
      await secondView.unmount()
    }
  })

  test('脏草稿切换取消保留草稿；确认后仅在历史快照加载成功时丢弃并进入只读预览', async () => {
    const { pending, readVersionFiles } = deferredVersionReads()
    const { ports, calls } = buildPorts({ readVersionFiles })
    const view = await renderSession(ports)
    try {
      view.act(() => view.ide.updateContent('SKILL.md', 'my unsaved draft'))
      expect(view.ide.dirtyCount).toBe(1)
      expect(view.ide.activeContent).toBe('my unsaved draft')

      // 未确认前不发起历史读取，也不丢弃草稿。
      view.act(() => view.ide.selectVersion('ver-2'))
      expect(view.ide.pendingVersionSwitch?.id).toBe('ver-2')
      expect(view.ide.pendingVersionSwitch?.versionLabel).toBe('v2')
      expect(calls.readVersionFiles).toHaveLength(0)
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.dirtyCount).toBe(1)
      expect(view.ide.activeContent).toBe('my unsaved draft')

      // 取消：草稿原样保留，无 IO。
      view.act(() => view.ide.cancelVersionSwitch())
      expect(view.ide.pendingVersionSwitch).toBeNull()
      expect(calls.readVersionFiles).toHaveLength(0)
      expect(view.ide.dirtyCount).toBe(1)
      expect(view.ide.activeContent).toBe('my unsaved draft')
      expect(view.ide.files[0]?.content).toBe('current content')

      // 确认：读取在途期间仍不丢弃，加载成功后才丢弃并进入预览。
      view.act(() => view.ide.selectVersion('ver-2'))
      expect(view.ide.pendingVersionSwitch?.id).toBe('ver-2')
      view.act(() => view.ide.confirmVersionSwitch())
      expect(view.ide.pendingVersionSwitch).toBeNull()
      expect(calls.readVersionFiles).toEqual([{ skillId: 's1', versionId: 'ver-2' }])
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.versionLoading).toBe(true)
      expect(view.ide.dirtyCount).toBe(1)
      expect(view.ide.activeContent).toBe('my unsaved draft')
      expect(view.ide.readonly).toBe(false)

      await view.act(async () => {
        pending[0]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      })
      await view.flush()
      expect(view.ide.previewing).toBe(true)
      expect(view.ide.previewVersionId).toBe('ver-2')
      expect(view.ide.activeContent).toBe('history v2')
      expect(view.ide.dirtyCount).toBe(0)
      expect(view.ide.dirty).toEqual({})
      expect(view.ide.readonly).toBe(true)
      expect(view.ide.versionLoading).toBe(false)

      view.act(() => view.ide.backToCurrent())
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.activeContent).toBe('current content')
      expect(view.ide.dirtyCount).toBe(0)
      expect(view.ide.readonly).toBe(false)
    } finally {
      await view.unmount()
    }
  })

  test('历史版本加载失败保留草稿与当前文件并报 load_failed，不伪造空快照；重试成功后才丢弃', async () => {
    const { pending, readVersionFiles } = deferredVersionReads()
    const { ports, calls } = buildPorts({ readVersionFiles })
    const view = await renderSession(ports)
    try {
      view.act(() => view.ide.updateContent('SKILL.md', 'draft kept on failure'))
      view.act(() => view.ide.selectVersion('ver-2'))
      view.act(() => view.ide.confirmVersionSwitch())
      expect(view.ide.dirtyCount).toBe(1)

      await view.act(async () => {
        pending[0]!.deferred.reject(new Error('read version failed'))
      })
      await view.flush()

      expect(view.ide.previewing).toBe(false)
      expect(view.ide.previewVersion).toBeNull()
      expect(view.ide.previewVersionId).toBeNull()
      expect(view.ide.versionLoading).toBe(false)
      expect(view.ide.loadingVersionId).toBeNull()
      expect(view.ide.pendingVersionSwitch).toBeNull()
      expect(view.ide.versionError).toBe('load_failed')
      expect(view.ide.dirtyCount).toBe(1)
      expect(view.ide.activeContent).toBe('draft kept on failure')
      expect(view.ide.files.map((f) => f.path)).toEqual(['SKILL.md'])
      expect(view.ide.files[0]?.content).toBe('current content')
      expect(view.ide.readonly).toBe(false)
      expect(calls.readSkillFiles).toBe(1)
      expect(calls.saveFiles).toHaveLength(0)

      // 重试需重新确认；加载成功后才丢弃草稿。
      view.act(() => view.ide.selectVersion('ver-2'))
      expect(view.ide.pendingVersionSwitch?.id).toBe('ver-2')
      view.act(() => view.ide.confirmVersionSwitch())
      expect(view.ide.versionError).toBeNull()
      await view.act(async () => {
        pending[1]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      })
      await view.flush()
      expect(view.ide.previewing).toBe(true)
      expect(view.ide.previewVersionId).toBe('ver-2')
      expect(view.ide.activeContent).toBe('history v2')
      expect(view.ide.dirtyCount).toBe(0)
      expect(view.ide.versionError).toBeNull()
    } finally {
      await view.unmount()
    }
  })

  test('回滚确认重读历史文件并以最新当前基线 CAS 保存新版本；成功后刷新并退出预览，防重复提交', async () => {
    const pending: PendingRead[] = []
    const saveDeferred = deferred<{ revision: string; conflict: boolean } | null>()
    let readFilesCount = 0
    let detailCount = 0
    const { ports, calls } = buildPorts({
      readSkillFiles: async () => {
        readFilesCount += 1
        return readFilesCount === 1
          ? { versionId: 'ver-3', files: CURRENT_FILES }
          : { versionId: 'ver-4', files: V2_FILES }
      },
      getSkillDetail: async () => {
        detailCount += 1
        return makeDetail({
          revision: detailCount === 1 ? 1 : 2,
          versions: detailCount === 1 ? [V3_CURRENT, V2, V1] : [V4, V3_CURRENT, V2, V1],
        })
      },
      readVersionFiles: (versionId) => {
        const d = deferred<SkillFilesSnapshot>()
        pending.push({ versionId, deferred: d })
        return d.promise
      },
      saveSkillFiles: async () => await saveDeferred.promise,
    })
    const view = await renderSession(ports)
    try {
      view.act(() => view.ide.selectVersion('ver-2'))
      await view.act(async () => {
        pending[0]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      })
      await view.flush()
      expect(view.ide.previewVersionId).toBe('ver-2')
      expect(calls.readVersionFiles).toEqual([{ skillId: 's1', versionId: 'ver-2' }])

      view.act(() => view.ide.requestRollback())
      expect(view.ide.rollbackConfirm?.id).toBe('ver-2')
      expect(view.ide.rollbackConfirm?.versionLabel).toBe('v2')
      expect(calls.saveFiles).toHaveLength(0)

      let firstPromise: Promise<boolean> = Promise.resolve(false)
      let secondResult: boolean | undefined
      await view.act(async () => {
        firstPromise = view.ide.confirmRollback()
        secondResult = await view.ide.confirmRollback()
      })
      expect(secondResult).toBe(false)
      expect(view.ide.rollbackConfirm).toBeNull()
      expect(view.ide.rollbackSubmitting).toBe(true)
      expect(calls.readVersionFiles).toEqual([
        { skillId: 's1', versionId: 'ver-2' },
        { skillId: 's1', versionId: 'ver-2' },
      ])
      expect(calls.saveFiles).toHaveLength(0)

      // 回滚先重读目标历史版本文件，再用当前基线 ver-3 做 CAS 保存。
      await view.act(async () => {
        pending[1]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
        await Promise.resolve()
        await Promise.resolve()
      })
      await view.flush()
      expect(calls.saveFiles).toHaveLength(1)
      expect(calls.saveFiles[0]).toEqual({
        skillId: 's1',
        files: V2_FILES,
        baseVersionId: 'ver-3',
      })
      expect(view.ide.rollbackSubmitting).toBe(true)
      expect(view.ide.previewing).toBe(true)

      // 保存飞行期再次确认：拒绝重复提交，不再发起读取或写入。
      let thirdResult = true
      await view.act(async () => {
        thirdResult = await view.ide.confirmRollback()
      })
      expect(thirdResult).toBe(false)
      expect(calls.readVersionFiles).toHaveLength(2)
      expect(calls.saveFiles).toHaveLength(1)

      await view.act(async () => {
        saveDeferred.resolve({ revision: 'ver-4', conflict: false })
      })
      let firstResult: boolean | undefined
      await view.act(async () => {
        firstResult = await firstPromise
      })
      await view.flush()
      expect(firstResult).toBe(true)
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.previewVersionId).toBeNull()
      expect(view.ide.rollbackSubmitting).toBe(false)
      expect(view.ide.rollbackConfirm).toBeNull()
      expect(view.ide.versionError).toBeNull()
      expect(view.ide.versions.map((v) => v.id)).toEqual(['ver-4', 'ver-3', 'ver-2', 'ver-1'])
      expect(view.ide.currentVersionId).toBe('ver-4')
      expect(view.ide.activeContent).toBe('history v2')
      expect(view.ide.readonly).toBe(false)
      expect(readFilesCount).toBe(2)
      expect(detailCount).toBe(2)
      expect(calls.saveFiles).toHaveLength(1)

      // 回滚成功后基线来自新的 readSkillFiles 快照（ver-4），旧历史版本保持不可变。
      view.act(() => view.ide.updateContent('SKILL.md', 'after rollback edit'))
      let saved = false
      await view.act(async () => {
        saved = await view.ide.save()
      })
      expect(saved).toBe(true)
      expect(calls.saveFiles).toHaveLength(2)
      expect(calls.saveFiles[1]?.baseVersionId).toBe('ver-4')
      expect(calls.saveFiles[1]?.files.find((f) => f.path === 'SKILL.md')?.content).toBe('after rollback edit')
    } finally {
      await view.unmount()
    }
  })

  test('回滚 CAS 冲突：报 rollback_conflict、不刷新不伪造新当前版本，当前基线保持不变', async () => {
    const { ports, calls } = buildPorts({
      saveSkillFiles: async (_skillId, files) => {
        if (files.some((f) => f.content === 'history v2')) return { revision: '', conflict: true }
        return { revision: 'ver-next', conflict: false }
      },
    })
    const view = await renderSession(ports)
    try {
      view.act(() => view.ide.selectVersion('ver-2'))
      await view.flush()
      view.act(() => view.ide.requestRollback())
      expect(view.ide.rollbackConfirm?.id).toBe('ver-2')

      let result: boolean | undefined
      await view.act(async () => {
        result = await view.ide.confirmRollback()
      })
      await view.flush()

      expect(result).toBe(false)
      expect(view.ide.versionError).toBe('rollback_conflict')
      expect(view.ide.rollbackSubmitting).toBe(false)
      expect(view.ide.rollbackConfirm).toBeNull()
      expect(view.ide.previewing).toBe(true)
      expect(view.ide.previewVersionId).toBe('ver-2')
      expect(view.ide.activeContent).toBe('history v2')
      expect(view.ide.readonly).toBe(true)
      expect(view.ide.currentVersionId).toBe('ver-3')
      expect(view.ide.versions.map((v) => v.id)).toEqual(['ver-3', 'ver-2', 'ver-1'])
      expect(calls.readVersionFiles).toHaveLength(2)
      expect(calls.saveFiles).toHaveLength(1)
      expect(calls.saveFiles[0]?.baseVersionId).toBe('ver-3')
      expect(calls.readSkillFiles).toBe(1)
      expect(calls.getSkillDetail).toBe(1)

      // 冲突后返回当前，基线仍是 ver-3；普通保存不会误用历史版本号。
      view.act(() => view.ide.backToCurrent())
      view.act(() => view.ide.updateContent('SKILL.md', 'after conflict draft'))
      let saved = false
      await view.act(async () => {
        saved = await view.ide.save()
      })
      expect(saved).toBe(true)
      expect(calls.saveFiles).toHaveLength(2)
      expect(calls.saveFiles[1]?.baseVersionId).toBe('ver-3')
    } finally {
      await view.unmount()
    }
  })

  test('回滚读取失败或保存返回 null/抛错：报 rollback_failed、保留预览且不伪造成功', async () => {
    // 读取失败：不调用 saveSkillFiles。
    const first = buildPorts({
      readVersionFiles: async (versionId) => {
        if (versionId === 'ver-2' && first.calls.readVersionFiles.length > 1) {
          throw new Error('historical read failed')
        }
        return { versionId, files: DEFAULT_VERSION_FILES[versionId] ?? [] }
      },
    })
    const view = await renderSession(first.ports)
    try {
      view.act(() => view.ide.selectVersion('ver-2'))
      await view.flush()
      view.act(() => view.ide.requestRollback())
      let result: boolean | undefined
      await view.act(async () => {
        result = await view.ide.confirmRollback()
      })
      expect(result).toBe(false)
      expect(view.ide.versionError).toBe('rollback_failed')
      expect(view.ide.previewing).toBe(true)
      expect(view.ide.previewVersionId).toBe('ver-2')
      expect(view.ide.activeContent).toBe('history v2')
      expect(view.ide.rollbackSubmitting).toBe(false)
      expect(view.ide.currentVersionId).toBe('ver-3')
      expect(first.calls.saveFiles).toHaveLength(0)
      expect(first.calls.readSkillFiles).toBe(1)
      expect(first.calls.getSkillDetail).toBe(1)
    } finally {
      await view.unmount()
    }

    // 保存返回 null：与失败等价。
    const second = buildPorts({ saveSkillFiles: async () => null })
    const secondView = await renderSession(second.ports)
    try {
      secondView.act(() => secondView.ide.selectVersion('ver-2'))
      await secondView.flush()
      secondView.act(() => secondView.ide.requestRollback())
      let result: boolean | undefined
      await secondView.act(async () => {
        result = await secondView.ide.confirmRollback()
      })
      expect(result).toBe(false)
      expect(secondView.ide.versionError).toBe('rollback_failed')
      expect(secondView.ide.previewing).toBe(true)
      expect(secondView.ide.currentVersionId).toBe('ver-3')
      expect(second.calls.saveFiles).toHaveLength(1)
      expect(second.calls.saveFiles[0]?.baseVersionId).toBe('ver-3')
      expect(second.calls.readSkillFiles).toBe(1)
      expect(second.calls.getSkillDetail).toBe(1)
    } finally {
      await secondView.unmount()
    }

    // 保存抛错：同上，不声称成功。
    const third = buildPorts({
      saveSkillFiles: async () => {
        throw new Error('network down')
      },
    })
    const thirdView = await renderSession(third.ports)
    try {
      thirdView.act(() => thirdView.ide.selectVersion('ver-2'))
      await thirdView.flush()
      thirdView.act(() => thirdView.ide.requestRollback())
      let result: boolean | undefined
      await thirdView.act(async () => {
        result = await thirdView.ide.confirmRollback()
      })
      expect(result).toBe(false)
      expect(thirdView.ide.versionError).toBe('rollback_failed')
      expect(thirdView.ide.previewing).toBe(true)
      expect(thirdView.ide.rollbackSubmitting).toBe(false)
      expect(thirdView.ide.currentVersionId).toBe('ver-3')
      expect(third.calls.readSkillFiles).toBe(1)
      expect(third.calls.getSkillDetail).toBe(1)
    } finally {
      await thirdView.unmount()
    }
  })

  test('非 owner 仍可只读浏览历史版本，但请求回滚 / 确认回滚均不写入', async () => {
    const { ports, calls } = buildPorts({ detail: makeDetail({ isOwner: false }) })
    const view = await renderSession(ports)
    try {
      expect(view.ide.isOwner).toBe(false)
      expect(view.ide.readonly).toBe(true)
      expect(view.ide.versions.map((v) => v.id)).toEqual(['ver-3', 'ver-2', 'ver-1'])

      view.act(() => view.ide.updateContent('SKILL.md', 'non-owner edit'))
      expect(view.ide.dirtyCount).toBe(0)

      view.act(() => view.ide.selectVersion('ver-2'))
      await view.flush()
      expect(calls.readVersionFiles).toEqual([{ skillId: 's1', versionId: 'ver-2' }])
      expect(view.ide.previewing).toBe(true)
      expect(view.ide.previewVersionId).toBe('ver-2')
      expect(view.ide.activeContent).toBe('history v2')
      expect(view.ide.readonly).toBe(true)

      let saved = true
      await view.act(async () => {
        saved = await view.ide.save()
      })
      expect(saved).toBe(false)
      expect(calls.saveFiles).toHaveLength(0)

      view.act(() => view.ide.requestRollback())
      expect(view.ide.rollbackConfirm).toBeNull()
      let rolledBack: boolean | undefined
      await view.act(async () => {
        rolledBack = await view.ide.confirmRollback()
      })
      expect(rolledBack).toBe(false)
      expect(calls.saveFiles).toHaveLength(0)
      expect(calls.readVersionFiles).toHaveLength(1)
      expect(view.ide.previewing).toBe(true)
      expect(view.ide.versionError).toBeNull()

      view.act(() => view.ide.backToCurrent())
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.activeContent).toBe('current content')
    } finally {
      await view.unmount()
    }
  })

  test('回滚在途时 reload / 卸载使迟到响应失效：不再保存或刷新，不伪造成功', async () => {
    // reload 打断回滚读取：迟到的 readSkillVersionFiles 响应不得触发保存。
    const pending: PendingRead[] = []
    const first = buildPorts({
      readVersionFiles: (versionId) => {
        const d = deferred<SkillFilesSnapshot>()
        pending.push({ versionId, deferred: d })
        return d.promise
      },
    })
    const view = await renderSession(first.ports)
    try {
      view.act(() => view.ide.selectVersion('ver-2'))
      await view.act(async () => {
        pending[0]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      })
      await view.flush()
      expect(view.ide.previewVersionId).toBe('ver-2')

      view.act(() => view.ide.requestRollback())
      let rollbackPromise: Promise<boolean> | undefined
      view.act(() => {
        rollbackPromise = view.ide.confirmRollback()
      })
      await view.flush()
      expect(pending).toHaveLength(2)
      expect(first.calls.saveFiles).toHaveLength(0)

      // 会话重新载入：代次推进，回滚在途读取应作废。
      view.act(() => view.ide.reload())
      await view.flush()
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.rollbackSubmitting).toBe(false)
      expect(view.ide.currentVersionId).toBe('ver-3')

      await view.act(async () => {
        pending[1]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      })
      await view.flush()
      let result: boolean | undefined
      await view.act(async () => {
        result = await rollbackPromise
      })
      expect(result).toBe(false)
      expect(first.calls.saveFiles).toHaveLength(0)
      expect(view.ide.previewing).toBe(false)
      expect(view.ide.currentVersionId).toBe('ver-3')
      expect(view.ide.versionError).toBeNull()
    } finally {
      await view.unmount()
    }

    // 卸载打断回滚保存：迟到成功回执不得触发刷新或改写状态。
    const saveDeferred = deferred<{ revision: string; conflict: boolean } | null>()
    const second = buildPorts({
      readVersionFiles: async (versionId) => ({ versionId, files: DEFAULT_VERSION_FILES[versionId] ?? [] }),
      saveSkillFiles: async () => await saveDeferred.promise,
    })
    const secondView = await renderSession(second.ports)
    let rollbackPromise2: Promise<boolean> | undefined
    try {
      secondView.act(() => secondView.ide.selectVersion('ver-2'))
      await secondView.flush()
      secondView.act(() => secondView.ide.requestRollback())
      secondView.act(() => {
        rollbackPromise2 = secondView.ide.confirmRollback()
      })
      await secondView.flush()
      expect(second.calls.saveFiles).toHaveLength(1)
      expect(second.calls.saveFiles[0]?.baseVersionId).toBe('ver-3')
      await secondView.unmount()
      await secondView.act(async () => {
        saveDeferred.resolve({ revision: 'ver-4', conflict: false })
      })
      let result: boolean | undefined
      await secondView.act(async () => {
        result = await rollbackPromise2
      })
      expect(result).toBe(false)
      // 卸载后不再 reload，也不改写当前会话。
      expect(second.calls.readSkillFiles).toBe(1)
      expect(second.calls.getSkillDetail).toBe(1)
      expect(second.calls.readVersionFiles).toHaveLength(2)
    } finally {
      await secondView.unmount()
    }
  })

  test('普通保存成功后刷新历史版本列表而不覆盖 baseRevision 或在途草稿', async () => {
    let detailCalls = 0
    const harness = buildPorts({
      getSkillDetail: async () => {
        detailCalls += 1
        return makeDetail({
          versions: detailCalls > 1 ? [V4, V3_CURRENT, V2, V1] : [V3_CURRENT, V2, V1],
        })
      },
      saveSkillFiles: async () => ({ revision: 'ver-4', conflict: false }),
    })
    const view = await renderSession(harness.ports)
    try {
      expect(view.ide.versions.map((v) => v.id)).toEqual(['ver-3', 'ver-2', 'ver-1'])
      view.act(() => view.ide.updateContent('SKILL.md', '# Updated'))
      await view.act(async () => {
        expect(await view.ide.save()).toBe(true)
      })
      await view.flush()
      expect(view.ide.currentVersionId).toBe('ver-4')
      expect(view.ide.versions.map((v) => v.id)).toEqual(['ver-4', 'ver-3', 'ver-2', 'ver-1'])
      expect(view.ide.activeContent).toBe('# Updated')
      expect(detailCalls).toBe(2)
    } finally {
      await view.unmount()
    }
  })
})
