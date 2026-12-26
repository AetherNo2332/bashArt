import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { SkillFilesSnapshot, SkillsPorts } from '../model/ports'
import {
  beginSubmit,
  detectConflict,
  dismissConflict,
  initialConflictState,
  isFlightActive,
  requestConfirm,
  settleSubmit,
} from '../model/conflict'
import type { ConflictResolution, ConflictState } from '../model/conflict'
import { languageFromPath } from '../model/language'
import { matchShortcut } from '../model/shortcuts'
import type { IdeViewMode, SkillPackageFile, SkillVersionSummary } from '../model/types'

export interface IdeTab {
  path: string
  pinned: boolean
}

export interface IdeDocState {
  serverFiles: SkillPackageFile[]
  draftFiles: SkillPackageFile[]
  dirty: Record<string, string>
  structDirty: boolean
}

/** 历史版本只读预览 / 回滚的错误分类；UI 据此映射到 loadFailed / rollbackFailed。 */
export type IdeVersionError = 'load_failed' | 'rollback_failed' | 'rollback_conflict'

interface IdePreviewState {
  version: SkillVersionSummary
  files: SkillPackageFile[]
  /** 只读快照回执里的版本号；永不写回 baseRevision（当前版本的 CAS 基线）。 */
  snapshotVersionId: string
}

export interface IdeSession {
  skillId: string
  skillName: string
  isOwner: boolean
  files: SkillPackageFile[]
  tabs: IdeTab[]
  activePath: string | null
  activeLanguage: string
  dirty: Record<string, string>
  dirtyCount: number
  view: IdeViewMode
  explorerOpen: boolean
  explorerWidth: number
  conflict: ConflictState
  loading: boolean
  readonly: boolean
  saveError: string | null
  quickOpenSignal: number
  activeContent: string
  /** 服务端 getSkillDetail(...).versions（最新在前）；当前版本由 currentVersionId 标出。 */
  versions: SkillVersionSummary[]
  /** 当前可编辑版本的 versionId（来自 readSkillFiles 原子快照，或正常保存回执）。 */
  currentVersionId: string
  previewing: boolean
  previewVersion: SkillVersionSummary | null
  previewVersionId: string | null
  versionLoading: boolean
  loadingVersionId: string | null
  versionError: IdeVersionError | null
  /** 脏草稿切换到历史版本前的二次确认目标；非 null 时 UI 展示确认框。 */
  pendingVersionSwitch: SkillVersionSummary | null
  /** 回滚二次确认目标；非 null 时 UI 展示确认框。 */
  rollbackConfirm: SkillVersionSummary | null
  rollbackSubmitting: boolean
  reload: () => void
  openFile: (path: string) => void
  pinFile: (path: string) => void
  closeFile: (path: string) => void
  setView: (view: IdeViewMode) => void
  toggleExplorer: () => void
  setExplorerWidth: (width: number) => void
  updateContent: (path: string, content: string) => void
  createFile: (rawPath: string) => boolean
  renameFile: (oldPath: string, rawNewPath: string) => boolean
  deleteFile: (path: string) => boolean
  discardFile: (path: string) => void
  discardAll: () => void
  requestResolution: (resolution: ConflictResolution) => void
  cancelResolution: () => void
  save: () => Promise<boolean>
  adoptServer: () => void
  exportDraft: () => SkillPackageFile[]
  /** 选择历史版本：脏草稿先弹确认；否则只读加载并进入预览；选择当前版本等价返回当前。 */
  selectVersion: (versionId: string) => void
  confirmVersionSwitch: () => void
  cancelVersionSwitch: () => void
  backToCurrent: () => void
  requestRollback: () => void
  cancelRollback: () => void
  confirmRollback: () => Promise<boolean>
}

const MIN_EXPLORER_WIDTH = 180
const MAX_EXPLORER_WIDTH = 520

let flightCounter = 0

function emptyDocState(): IdeDocState {
  return { serverFiles: [], draftFiles: [], dirty: {}, structDirty: false }
}

function normalizeRelPath(raw: string): string | null {
  const cleaned = raw.trim().replace(/\\/g, '/').replace(/^\/+/, '')
  if (cleaned === '' || cleaned.endsWith('/')) return null
  const segments = cleaned.split('/')
  if (segments.some((seg) => seg === '' || seg === '.' || seg === '..')) return null
  return segments.join('/')
}

/**
 * 原子合并保存成功回执：只清除与提交快照完全一致的 dirty 项，
 * 保留保存飞行期间发生的任何按键编辑、增删改名；若路径清单变化则维持 structDirty=true。
 */
export function applySaveSuccess(
  current: IdeDocState,
  submittedFiles: readonly SkillPackageFile[],
  submittedDirty: Readonly<Record<string, string>>,
): IdeDocState {
  const submittedByPath = new Map(submittedFiles.map((file) => [file.path, file]))
  const nextDraftFiles = current.draftFiles.map((file) => submittedByPath.get(file.path) ?? file)
  const nextDirty: Record<string, string> = {}
  for (const [path, value] of Object.entries(current.dirty)) {
    const wasSubmitted = Object.prototype.hasOwnProperty.call(submittedDirty, path)
    if (!wasSubmitted || submittedDirty[path] !== value) {
      nextDirty[path] = value
    }
  }
  const pathsChanged =
    submittedFiles.length !== current.draftFiles.length ||
    submittedFiles.some((file, index) => file.path !== current.draftFiles[index]?.path)

  return {
    serverFiles: [...submittedFiles],
    draftFiles: nextDraftFiles,
    dirty: nextDirty,
    structDirty: pathsChanged,
  }
}

/**
 * 工作台 IDE 会话：文件清单 / 增删改草稿 / 标签页 / 脏检查 / 视图切换 / 冲突状态机。
 * 非 owner 技能自动置为只读；保存时将草稿整包经 `baseVersionId` CAS 原子写入新版本。
 */
export function useIdeSession(ports: SkillsPorts, skillId: string): IdeSession {
  const [skillName, setSkillName] = useState('')
  const [isOwner, setIsOwner] = useState(false)
  const [doc, setDoc] = useState<IdeDocState>(emptyDocState)
  const [tabs, setTabs] = useState<IdeTab[]>([])
  const [activePath, setActivePath] = useState<string | null>(null)
  const [view, setView] = useState<IdeViewMode>('edit')
  const [explorerOpen, setExplorerOpen] = useState(true)
  const [explorerWidth, setExplorerWidthState] = useState(280)
  const [conflict, setConflict] = useState<ConflictState>(initialConflictState())
  const [loading, setLoading] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [quickOpenSignal, setQuickOpenSignal] = useState(0)
  const [versions, setVersions] = useState<SkillVersionSummary[]>([])
  const [currentVersionId, setCurrentVersionId] = useState('')
  const [preview, setPreview] = useState<IdePreviewState | null>(null)
  const [previewTabs, setPreviewTabs] = useState<IdeTab[]>([])
  const [previewActivePath, setPreviewActivePath] = useState<string | null>(null)
  const [versionLoading, setVersionLoading] = useState(false)
  const [loadingVersionId, setLoadingVersionId] = useState<string | null>(null)
  const [versionError, setVersionError] = useState<IdeVersionError | null>(null)
  const [pendingVersionSwitch, setPendingVersionSwitch] = useState<SkillVersionSummary | null>(null)
  const [rollbackConfirm, setRollbackConfirm] = useState<SkillVersionSummary | null>(null)
  const [rollbackSubmitting, setRollbackSubmitting] = useState(false)
  const baseRevision = useRef<string>('')
  const savingRef = useRef(false)
  const sessionGenRef = useRef(0)
  /** 预览请求代次：新选择 / 返回当前 / 回滚 / reload 都会作废旧响应。 */
  const previewGenRef = useRef(0)
  const rollbackingRef = useRef(false)

  const previewing = preview !== null
  const readonly = !ports.available || !isOwner || previewing

  const fetchSession = useCallback(async (gen: number, isAlive: () => boolean): Promise<boolean> => {
    try {
      const [snapshot, detail] = await Promise.all([
        ports.readSkillFiles(skillId),
        ports.getSkillDetail(skillId).catch(() => null),
      ])
      if (!isAlive() || sessionGenRef.current !== gen) return false
      // baseVersionId 仅来自 readSkillFiles 的原子快照，绝不被并发 getSkillDetail 覆盖。
      baseRevision.current = snapshot.versionId
      setCurrentVersionId(snapshot.versionId)
      setVersions(detail?.versions ?? [])
      setDoc({
        serverFiles: snapshot.files,
        draftFiles: snapshot.files,
        dirty: {},
        structDirty: false,
      })
      setSkillName(detail?.name ?? '')
      setIsOwner(detail ? detail.isOwner : false)
      setTabs(snapshot.files.slice(0, 1).map((file) => ({ path: file.path, pinned: false })))
      setActivePath(snapshot.files[0]?.path ?? null)
      setConflict(initialConflictState())
      return true
    } catch {
      if (!isAlive() || sessionGenRef.current !== gen) return false
      setSaveError('load_failed')
      return false
    }
  }, [ports, skillId])

  const reload = useCallback(() => {
    const gen = ++sessionGenRef.current
    previewGenRef.current += 1
    let alive = true
    savingRef.current = false
    rollbackingRef.current = false
    setLoading(true)
    setSaveError(null)
    setPreview(null)
    setPreviewTabs([])
    setPreviewActivePath(null)
    setVersionLoading(false)
    setLoadingVersionId(null)
    setVersionError(null)
    setPendingVersionSwitch(null)
    setRollbackConfirm(null)
    setRollbackSubmitting(false)
    void fetchSession(gen, () => alive)
      .finally(() => {
        if (alive && sessionGenRef.current === gen) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [fetchSession])

  useEffect(() => {
    const dispose = reload()
    return () => {
      dispose?.()
      sessionGenRef.current += 1
      previewGenRef.current += 1
    }
  }, [reload])

  const openFile = useCallback((path: string) => {
    if (preview !== null) {
      if (!preview.files.some((file) => file.path === path)) return
      setPreviewTabs((prev) => (prev.some((tab) => tab.path === path) ? prev : [...prev, { path, pinned: false }]))
      setPreviewActivePath(path)
      return
    }
    setTabs((prev) => (prev.some((tab) => tab.path === path) ? prev : [...prev, { path, pinned: false }]))
    setActivePath(path)
  }, [preview])

  const pinFile = useCallback((path: string) => {
    if (preview !== null) {
      setPreviewTabs((prev) => prev.map((tab) => (tab.path === path ? { ...tab, pinned: true } : tab)))
      return
    }
    setTabs((prev) => prev.map((tab) => (tab.path === path ? { ...tab, pinned: true } : tab)))
  }, [preview])

  const closeFile = useCallback((path: string) => {
    if (preview !== null) {
      setPreviewTabs((prev) => {
        const index = prev.findIndex((tab) => tab.path === path)
        const next = prev.filter((tab) => tab.path !== path)
        if (previewActivePath !== path) return next
        const neighbor = next[Math.min(index, next.length - 1)]
        setPreviewActivePath(neighbor?.path ?? null)
        return next
      })
      return
    }
    setTabs((prev) => {
      const index = prev.findIndex((tab) => tab.path === path)
      const next = prev.filter((tab) => tab.path !== path)
      if (activePath !== path) return next
      const neighbor = next[Math.min(index, next.length - 1)]
      setActivePath(neighbor?.path ?? null)
      return next
    })
  }, [preview, previewActivePath, activePath])

  const toggleExplorer = useCallback(() => setExplorerOpen((open) => !open), [])

  const setExplorerWidth = useCallback((width: number) => {
    const clamped = Math.min(MAX_EXPLORER_WIDTH, Math.max(MIN_EXPLORER_WIDTH, width))
    setExplorerWidthState(clamped)
  }, [])

  const updateContent = useCallback((path: string, content: string) => {
    if (readonly) return
    setSaveError(null)
    setDoc((prev) => ({ ...prev, dirty: { ...prev.dirty, [path]: content } }))
  }, [readonly])

  const createFile = useCallback((rawPath: string): boolean => {
    if (readonly) return false
    const path = normalizeRelPath(rawPath)
    if (path === null) return false
    if (doc.draftFiles.some((file) => file.path.toLowerCase() === path.toLowerCase())) return false
    const created: SkillPackageFile = {
      path,
      content: '',
      language: languageFromPath(path),
      sizeBytes: 0,
      modifiedAt: Date.now(),
    }
    setDoc((prev) => {
      if (prev.draftFiles.some((file) => file.path.toLowerCase() === path.toLowerCase())) return prev
      return {
        ...prev,
        draftFiles: [...prev.draftFiles, created],
        dirty: { ...prev.dirty, [path]: '' },
        structDirty: true,
      }
    })
    setTabs((prev) => (prev.some((tab) => tab.path === path) ? prev : [...prev, { path, pinned: false }]))
    setActivePath(path)
    setSaveError(null)
    return true
  }, [readonly, doc.draftFiles])

  const renameFile = useCallback((oldPath: string, rawNewPath: string): boolean => {
    if (readonly) return false
    const nextPath = normalizeRelPath(rawNewPath)
    if (nextPath === null || nextPath === oldPath) return false
    if (doc.draftFiles.some((file) => file.path.toLowerCase() === nextPath.toLowerCase())) return false
    setDoc((prev) => {
      if (prev.draftFiles.some((file) => file.path.toLowerCase() === nextPath.toLowerCase())) return prev
      const currentContent = prev.dirty[oldPath] ?? prev.draftFiles.find((f) => f.path === oldPath)?.content ?? ''
      const nextDirty = { ...prev.dirty }
      delete nextDirty[oldPath]
      nextDirty[nextPath] = currentContent
      return {
        ...prev,
        draftFiles: prev.draftFiles.map((file) =>
          file.path === oldPath
            ? { ...file, path: nextPath, language: languageFromPath(nextPath), modifiedAt: Date.now() }
            : file,
        ),
        dirty: nextDirty,
        structDirty: true,
      }
    })
    setTabs((prev) => prev.map((tab) => (tab.path === oldPath ? { ...tab, path: nextPath } : tab)))
    if (activePath === oldPath) setActivePath(nextPath)
    setSaveError(null)
    return true
  }, [readonly, doc.draftFiles, activePath])

  const deleteFile = useCallback((path: string): boolean => {
    if (readonly) return false
    if (doc.draftFiles.length <= 1) return false
    const nextFiles = doc.draftFiles.filter((file) => file.path !== path)
    setDoc((prev) => {
      if (prev.draftFiles.length <= 1) return prev
      const nextDirty = { ...prev.dirty }
      delete nextDirty[path]
      return {
        ...prev,
        draftFiles: prev.draftFiles.filter((file) => file.path !== path),
        dirty: nextDirty,
        structDirty: true,
      }
    })
    setTabs((prev) => prev.filter((tab) => tab.path !== path))
    if (activePath === path) {
      setActivePath(nextFiles[0]?.path ?? null)
    }
    setSaveError(null)
    return true
  }, [readonly, doc.draftFiles, activePath])

  const discardFile = useCallback((path: string) => {
    if (readonly) return
    setDoc((prev) => {
      const nextDirty = { ...prev.dirty }
      delete nextDirty[path]
      return { ...prev, dirty: nextDirty }
    })
  }, [readonly])

  const discardAll = useCallback(() => {
    if (readonly) return
    setDoc((prev) => ({
      ...prev,
      draftFiles: prev.serverFiles,
      dirty: {},
      structDirty: false,
    }))
    setSaveError(null)
    setTabs((prev) => prev.filter((tab) => doc.serverFiles.some((f) => f.path === tab.path)))
    if (activePath && !doc.serverFiles.some((f) => f.path === activePath)) {
      setActivePath(doc.serverFiles[0]?.path ?? null)
    }
  }, [readonly, doc.serverFiles, activePath])

  const requestResolution = useCallback((resolution: ConflictResolution) => {
    setConflict((prev) => requestConfirm(prev, resolution))
  }, [])

  const cancelResolution = useCallback(() => setConflict(dismissConflict()), [])

  const filesForSave = useMemo(
    () =>
      doc.draftFiles.map((file) => {
        const content = doc.dirty[file.path] ?? file.content
        return {
          ...file,
          content,
          sizeBytes: new TextEncoder().encode(content).byteLength,
          modifiedAt: Date.now(),
        }
      }),
    [doc.draftFiles, doc.dirty],
  )

  /** 当前编辑草稿的脏项计数；预览历史版本时对外按只读 0 呈现（草稿未被触碰时保留在 doc）。 */
  const unsavedCount = Object.keys(doc.dirty).length + (doc.structDirty ? 1 : 0)

  const save = useCallback(async (): Promise<boolean> => {
    if (readonly || savingRef.current || conflict.status === 'submitting') return false
    const flightRef = `${skillId}:${Date.now()}:${flightCounter++}`
    if (isFlightActive(conflict, flightRef)) return false

    const gen = sessionGenRef.current
    const submittedFiles = filesForSave
    const submittedDirty = { ...doc.dirty }
    savingRef.current = true
    setConflict((prev) => beginSubmit(prev, flightRef))
    setSaveError(null)

    try {
      const result = await ports.saveSkillFiles(skillId, submittedFiles, baseRevision.current)
      if (sessionGenRef.current !== gen) return false
      if (result === null) {
        setConflict((prev) => settleSubmit(prev, false))
        setSaveError('save_failed')
        return false
      }
      if (result.conflict) {
        setConflict((prev) => detectConflict(prev, 'revision_conflict'))
        return false
      }
      baseRevision.current = result.revision
      setCurrentVersionId(result.revision)
      setDoc((prev) => applySaveSuccess(prev, submittedFiles, submittedDirty))
      setConflict((prev) => settleSubmit(prev, true))
      // 刷新历史版本清单；绝不用 detail 覆盖 baseRevision 或当前编辑草稿。
      void ports
        .getSkillDetail(skillId)
        .then((detail) => {
          if (sessionGenRef.current === gen && detail !== null) setVersions(detail.versions)
        })
        .catch(() => undefined)
      return true
    } catch {
      if (sessionGenRef.current !== gen) return false
      setConflict((prev) => settleSubmit(prev, false))
      setSaveError('save_failed')
      return false
    } finally {
      if (sessionGenRef.current === gen) savingRef.current = false
    }
  }, [readonly, ports, skillId, filesForSave, doc.dirty, conflict])

  const adoptServer = useCallback(() => {
    reload()
  }, [reload])

  const exportDraft = useCallback((): SkillPackageFile[] => filesForSave, [filesForSave])

  /**
   * 加载历史版本只读快照。请求代次 + 会话代次双重校验：过期响应一律丢弃。
   * `discardDraft` 仅在确认切换且快照成功返回后才丢弃当前草稿；失败时草稿原样保留。
   */
  const loadPreview = useCallback((version: SkillVersionSummary, discardDraft: boolean) => {
    const sessionGen = sessionGenRef.current
    const requestGen = ++previewGenRef.current
    const serverFilesForDiscard = doc.serverFiles
    setVersionError(null)
    setRollbackConfirm(null)
    setVersionLoading(true)
    setLoadingVersionId(version.id)
    void (async () => {
      let snapshot: SkillFilesSnapshot | null = null
      try {
        snapshot = await ports.readSkillVersionFiles(skillId, version.id)
      } catch {
        snapshot = null
      }
      if (sessionGenRef.current !== sessionGen || previewGenRef.current !== requestGen) return
      if (snapshot === null || snapshot === undefined || !Array.isArray(snapshot.files)) {
        setVersionLoading(false)
        setLoadingVersionId(null)
        setVersionError('load_failed')
        return
      }
      if (discardDraft) {
        setDoc((prev) => ({ ...prev, draftFiles: prev.serverFiles, dirty: {}, structDirty: false }))
        setConflict(initialConflictState())
        setSaveError(null)
        setTabs((prev) => {
          const kept = prev.filter((tab) => serverFilesForDiscard.some((file) => file.path === tab.path))
          return kept.length > 0
            ? kept
            : serverFilesForDiscard.slice(0, 1).map((file) => ({ path: file.path, pinned: false }))
        })
        setActivePath((prev) =>
          prev !== null && serverFilesForDiscard.some((file) => file.path === prev)
            ? prev
            : (serverFilesForDiscard[0]?.path ?? null),
        )
      }
      const files = snapshot.files
      setPreview({
        version,
        files,
        snapshotVersionId: snapshot.versionId || version.id,
      })
      setPreviewTabs((prev) => {
        const kept = prev.filter((tab) => files.some((file) => file.path === tab.path))
        return kept.length > 0 ? kept : files.slice(0, 1).map((file) => ({ path: file.path, pinned: false }))
      })
      setPreviewActivePath((prev) =>
        prev !== null && files.some((file) => file.path === prev) ? prev : (files[0]?.path ?? null),
      )
      setVersionLoading(false)
      setLoadingVersionId(null)
      setPendingVersionSwitch(null)
    })()
  }, [doc.serverFiles, ports, skillId])

  /** 返回当前编辑快照：作废在途预览请求，当前草稿 / 标签页 / 活动文件保持原状。 */
  const backToCurrent = useCallback(() => {
    if (rollbackingRef.current) return
    previewGenRef.current += 1
    setPreview(null)
    setPreviewTabs([])
    setPreviewActivePath(null)
    setVersionLoading(false)
    setLoadingVersionId(null)
    setVersionError(null)
    setPendingVersionSwitch(null)
    setRollbackConfirm(null)
  }, [])

  const selectVersion = useCallback((versionId: string) => {
    if (rollbackingRef.current) return
    if (versionId === currentVersionId) {
      backToCurrent()
      return
    }
    const target = versions.find((version) => version.id === versionId)
    if (!target) return
    if (preview !== null && preview.version.id === versionId) return
    if (preview === null && unsavedCount > 0) {
      setVersionError(null)
      setPendingVersionSwitch(target)
      return
    }
    setPendingVersionSwitch(null)
    setVersionError(null)
    loadPreview(target, false)
  }, [backToCurrent, currentVersionId, versions, preview, unsavedCount, loadPreview])

  const confirmVersionSwitch = useCallback(() => {
    const target = pendingVersionSwitch
    if (target === null || rollbackingRef.current) return
    setPendingVersionSwitch(null)
    loadPreview(target, true)
  }, [pendingVersionSwitch, loadPreview])

  const cancelVersionSwitch = useCallback(() => setPendingVersionSwitch(null), [])

  const requestRollback = useCallback(() => {
    if (preview === null || versionLoading || rollbackingRef.current) return
    if (!ports.available || !isOwner) return
    setVersionError(null)
    setRollbackConfirm(preview.version)
  }, [preview, versionLoading, ports.available, isOwner])

  const cancelRollback = useCallback(() => {
    if (rollbackingRef.current) return
    setRollbackConfirm(null)
  }, [])

  /**
   * 回滚为新版本：重新读取目标历史版本文件，再以当前 baseRevision 为基线 CAS 保存；
   * 不改写历史版本、不把历史快照版本号写入 baseRevision；成功后经 readSkillFiles 重新载入当前会话。
   */
  const confirmRollback = useCallback(async (): Promise<boolean> => {
    if (rollbackingRef.current) return false
    const target = rollbackConfirm ?? (preview !== null ? preview.version : null)
    if (target === null || preview === null) return false
    if (!ports.available || !isOwner) {
      setRollbackConfirm(null)
      return false
    }
    const sessionGen = sessionGenRef.current
    const requestGen = ++previewGenRef.current
    rollbackingRef.current = true
    setRollbackSubmitting(true)
    setRollbackConfirm(null)
    setVersionError(null)
    let saved = false
    try {
      let snapshot: SkillFilesSnapshot | null = null
      try {
        snapshot = await ports.readSkillVersionFiles(skillId, target.id)
      } catch {
        snapshot = null
      }
      if (sessionGenRef.current !== sessionGen || previewGenRef.current !== requestGen) return false
      if (snapshot === null || snapshot === undefined || !Array.isArray(snapshot.files)) {
        setVersionError('rollback_failed')
        return false
      }
      let result: { revision: string; conflict: boolean } | null = null
      try {
        result = await ports.saveSkillFiles(skillId, snapshot.files, baseRevision.current)
      } catch {
        result = null
      }
      if (sessionGenRef.current !== sessionGen || previewGenRef.current !== requestGen) return false
      if (result === null) {
        setVersionError('rollback_failed')
        return false
      }
      if (result.conflict) {
        setVersionError('rollback_conflict')
        return false
      }
      saved = true
    } finally {
      if (!saved && sessionGenRef.current === sessionGen) {
        rollbackingRef.current = false
        setRollbackSubmitting(false)
      }
    }

    rollbackingRef.current = false
    setRollbackSubmitting(false)
    setRollbackConfirm(null)
    setPreview(null)
    setPreviewTabs([])
    setPreviewActivePath(null)
    setVersionLoading(false)
    setLoadingVersionId(null)
    setVersionError(null)
    setPendingVersionSwitch(null)
    savingRef.current = false
    setSaveError(null)
    previewGenRef.current += 1
    const refreshGen = ++sessionGenRef.current
    setLoading(true)
    const refreshed = await fetchSession(refreshGen, () => true)
    if (sessionGenRef.current === refreshGen) setLoading(false)
    return refreshed
  }, [rollbackConfirm, preview, ports, isOwner, skillId, fetchSession])

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const shortcut = matchShortcut(event)
      if (shortcut === null) return
      event.preventDefault()
      if (shortcut === 'save') void save()
      else if (shortcut === 'quickOpen') setQuickOpenSignal((signal) => signal + 1)
      else toggleExplorer()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [save, toggleExplorer])

  const visibleFiles = preview !== null ? preview.files : doc.draftFiles
  const visibleTabs = preview !== null ? previewTabs : tabs
  const visibleActivePath = preview !== null ? previewActivePath : activePath
  const activeFile = useMemo(
    () => visibleFiles.find((file) => file.path === visibleActivePath) ?? null,
    [visibleFiles, visibleActivePath],
  )
  const activeContent =
    activeFile === null
      ? ''
      : preview !== null
        ? activeFile.content
        : (doc.dirty[activeFile.path] ?? activeFile.content)
  const activeLanguage = activeFile?.language ?? 'plaintext'

  return {
    skillId,
    skillName,
    isOwner,
    files: visibleFiles,
    tabs: visibleTabs,
    activePath: visibleActivePath,
    activeLanguage,
    dirty: preview !== null ? {} : doc.dirty,
    dirtyCount: preview !== null ? 0 : unsavedCount,
    view,
    explorerOpen,
    explorerWidth,
    conflict,
    loading,
    readonly,
    saveError,
    quickOpenSignal,
    activeContent,
    versions,
    currentVersionId,
    previewing,
    previewVersion: preview?.version ?? null,
    previewVersionId: preview?.version.id ?? null,
    versionLoading,
    loadingVersionId,
    versionError,
    pendingVersionSwitch,
    rollbackConfirm,
    rollbackSubmitting,
    reload,
    openFile,
    pinFile,
    closeFile,
    setView,
    toggleExplorer,
    setExplorerWidth,
    updateContent,
    createFile,
    renameFile,
    deleteFile,
    discardFile,
    discardAll,
    requestResolution,
    cancelResolution,
    save,
    adoptServer,
    exportDraft,
    selectVersion,
    confirmVersionSwitch,
    cancelVersionSwitch,
    backToCurrent,
    requestRollback,
    cancelRollback,
    confirmRollback,
  }
}
