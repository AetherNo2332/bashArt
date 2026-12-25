import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { SkillsPorts } from '../model/ports'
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
import type { IdeViewMode, SkillPackageFile } from '../model/types'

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
  const baseRevision = useRef<string>('')
  const savingRef = useRef(false)
  const sessionGenRef = useRef(0)

  const readonly = !ports.available || !isOwner

  const reload = useCallback(() => {
    const gen = ++sessionGenRef.current
    let alive = true
    savingRef.current = false
    setLoading(true)
    setSaveError(null)
    Promise.all([
      ports.readSkillFiles(skillId),
      ports.getSkillDetail(skillId).catch(() => null),
    ])
      .then(([snapshot, detail]) => {
        if (!alive || sessionGenRef.current !== gen) return
        // baseVersionId 仅来自 readSkillFiles 的原子快照，绝不被并发 getSkillDetail 覆盖。
        baseRevision.current = snapshot.versionId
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
      })
      .catch(() => {
        if (!alive || sessionGenRef.current !== gen) return
        setSaveError('load_failed')
      })
      .finally(() => {
        if (alive && sessionGenRef.current === gen) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [ports, skillId])

  useEffect(() => {
    const dispose = reload()
    return () => {
      dispose?.()
      sessionGenRef.current += 1
    }
  }, [reload])

  const openFile = useCallback((path: string) => {
    setTabs((prev) => (prev.some((tab) => tab.path === path) ? prev : [...prev, { path, pinned: false }]))
    setActivePath(path)
  }, [])

  const pinFile = useCallback((path: string) => {
    setTabs((prev) => prev.map((tab) => (tab.path === path ? { ...tab, pinned: true } : tab)))
  }, [])

  const closeFile = useCallback((path: string) => {
    setTabs((prev) => {
      const index = prev.findIndex((tab) => tab.path === path)
      const next = prev.filter((tab) => tab.path !== path)
      if (activePath !== path) return next
      const neighbor = next[Math.min(index, next.length - 1)]
      setActivePath(neighbor?.path ?? null)
      return next
    })
  }, [activePath])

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
    setDoc((prev) => {
      const nextDirty = { ...prev.dirty }
      delete nextDirty[path]
      return { ...prev, dirty: nextDirty }
    })
  }, [])

  const discardAll = useCallback(() => {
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
  }, [doc.serverFiles, activePath])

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

  const dirtyCount = Object.keys(doc.dirty).length + (doc.structDirty ? 1 : 0)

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
      setDoc((prev) => applySaveSuccess(prev, submittedFiles, submittedDirty))
      setConflict((prev) => settleSubmit(prev, true))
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

  const activeFile = useMemo(
    () => doc.draftFiles.find((file) => file.path === activePath) ?? null,
    [doc.draftFiles, activePath],
  )
  const activeContent = activeFile === null ? '' : (doc.dirty[activeFile.path] ?? activeFile.content)
  const activeLanguage = activeFile?.language ?? 'plaintext'

  return {
    skillId,
    skillName,
    isOwner,
    files: doc.draftFiles,
    tabs,
    activePath,
    activeLanguage,
    dirty: doc.dirty,
    dirtyCount,
    view,
    explorerOpen,
    explorerWidth,
    conflict,
    loading,
    readonly,
    saveError,
    quickOpenSignal,
    activeContent,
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
  }
}
