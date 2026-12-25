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
import { matchShortcut } from '../model/shortcuts'
import type { IdeViewMode, SkillPackageFile } from '../model/types'

export interface IdeTab {
  path: string
  pinned: boolean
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

function normalizeRelPath(raw: string): string | null {
  const cleaned = raw.trim().replace(/\\/g, '/').replace(/^\/+/, '')
  if (cleaned === '' || cleaned.endsWith('/')) return null
  const segments = cleaned.split('/')
  if (segments.some((seg) => seg === '' || seg === '.' || seg === '..')) return null
  return segments.join('/')
}

function guessLanguage(filePath: string): string {
  const dot = filePath.lastIndexOf('.')
  const ext = dot >= 0 ? filePath.slice(dot + 1).toLowerCase() : ''
  switch (ext) {
    case 'md':
    case 'markdown':
      return 'markdown'
    case 'json':
      return 'json'
    case 'yaml':
    case 'yml':
      return 'yaml'
    case 'js':
    case 'mjs':
    case 'jsx':
      return 'javascript'
    case 'ts':
    case 'mts':
    case 'tsx':
      return 'typescript'
    case 'py':
      return 'python'
    case 'sh':
    case 'bash':
      return 'shell'
    default:
      return 'plaintext'
  }
}

/**
 * 工作台 IDE 会话：文件清单 / 增删改草稿 / 标签页 / 脏检查 / 视图切换 / 冲突状态机。
 * 非 owner 技能自动置为只读；保存时将草稿整包经 `baseVersionId` CAS 原子写入新版本。
 */
export function useIdeSession(ports: SkillsPorts, skillId: string): IdeSession {
  const [skillName, setSkillName] = useState('')
  const [isOwner, setIsOwner] = useState(false)
  const [serverFiles, setServerFiles] = useState<SkillPackageFile[]>([])
  const [draftFiles, setDraftFiles] = useState<SkillPackageFile[]>([])
  const [structDirty, setStructDirty] = useState(false)
  const [tabs, setTabs] = useState<IdeTab[]>([])
  const [activePath, setActivePath] = useState<string | null>(null)
  const [dirty, setDirty] = useState<Record<string, string>>({})
  const [view, setView] = useState<IdeViewMode>('edit')
  const [explorerOpen, setExplorerOpen] = useState(true)
  const [explorerWidth, setExplorerWidthState] = useState(280)
  const [conflict, setConflict] = useState<ConflictState>(initialConflictState())
  const [loading, setLoading] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [quickOpenSignal, setQuickOpenSignal] = useState(0)
  const baseRevision = useRef<string>('')

  const readonly = !ports.available || !isOwner

  const reload = useCallback(() => {
    let alive = true
    setLoading(true)
    setSaveError(null)
    Promise.all([
      ports.readSkillFiles(skillId),
      ports.getSkillDetail(skillId).catch(() => null),
    ])
      .then(([fileList, detail]) => {
        if (!alive) return
        setServerFiles(fileList)
        setDraftFiles(fileList)
        setStructDirty(false)
        setSkillName(detail?.name ?? '')
        setIsOwner(detail ? detail.isOwner : false)
        setTabs(fileList.slice(0, 1).map((file) => ({ path: file.path, pinned: false })))
        setActivePath(fileList[0]?.path ?? null)
        setDirty({})
        setConflict(initialConflictState())
      })
      .catch(() => {
        if (!alive) return
        setSaveError('load_failed')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [ports, skillId])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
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
    setDirty((prev) => ({ ...prev, [path]: content }))
  }, [readonly])

  const createFile = useCallback((rawPath: string): boolean => {
    if (readonly) return false
    const path = normalizeRelPath(rawPath)
    if (path === null) return false
    if (draftFiles.some((file) => file.path.toLowerCase() === path.toLowerCase())) return false
    const created: SkillPackageFile = {
      path,
      content: '',
      language: guessLanguage(path),
      sizeBytes: 0,
      modifiedAt: Date.now(),
    }
    setDraftFiles((prev) => [...prev, created])
    setDirty((prev) => ({ ...prev, [path]: '' }))
    setTabs((prev) => [...prev, { path, pinned: false }])
    setActivePath(path)
    setStructDirty(true)
    setSaveError(null)
    return true
  }, [readonly, draftFiles])

  const renameFile = useCallback((oldPath: string, rawNewPath: string): boolean => {
    if (readonly) return false
    const nextPath = normalizeRelPath(rawNewPath)
    if (nextPath === null || nextPath === oldPath) return false
    if (draftFiles.some((file) => file.path.toLowerCase() === nextPath.toLowerCase())) return false
    const currentContent = dirty[oldPath] ?? draftFiles.find((f) => f.path === oldPath)?.content ?? ''
    setDraftFiles((prev) =>
      prev.map((file) =>
        file.path === oldPath
          ? { ...file, path: nextPath, language: guessLanguage(nextPath), modifiedAt: Date.now() }
          : file,
      ),
    )
    setDirty((prev) => {
      const next = { ...prev }
      delete next[oldPath]
      next[nextPath] = currentContent
      return next
    })
    setTabs((prev) => prev.map((tab) => (tab.path === oldPath ? { ...tab, path: nextPath } : tab)))
    if (activePath === oldPath) setActivePath(nextPath)
    setStructDirty(true)
    setSaveError(null)
    return true
  }, [readonly, draftFiles, dirty, activePath])

  const deleteFile = useCallback((path: string): boolean => {
    if (readonly) return false
    if (draftFiles.length <= 1) return false
    const nextFiles = draftFiles.filter((file) => file.path !== path)
    setDraftFiles(nextFiles)
    setDirty((prev) => {
      const next = { ...prev }
      delete next[path]
      return next
    })
    setTabs((prev) => prev.filter((tab) => tab.path !== path))
    if (activePath === path) {
      setActivePath(nextFiles[0]?.path ?? null)
    }
    setStructDirty(true)
    setSaveError(null)
    return true
  }, [readonly, draftFiles, activePath])

  const discardFile = useCallback((path: string) => {
    setDirty((prev) => {
      const next = { ...prev }
      delete next[path]
      return next
    })
  }, [])

  const discardAll = useCallback(() => {
    setDraftFiles(serverFiles)
    setDirty({})
    setStructDirty(false)
    setSaveError(null)
    setTabs((prev) => prev.filter((tab) => serverFiles.some((f) => f.path === tab.path)))
    if (activePath && !serverFiles.some((f) => f.path === activePath)) {
      setActivePath(serverFiles[0]?.path ?? null)
    }
  }, [serverFiles, activePath])

  const requestResolution = useCallback((resolution: ConflictResolution) => {
    setConflict((prev) => requestConfirm(prev, resolution))
  }, [])

  const cancelResolution = useCallback(() => setConflict(dismissConflict()), [])

  const filesForSave = useMemo(
    () =>
      draftFiles.map((file) => {
        const content = dirty[file.path] ?? file.content
        return {
          ...file,
          content,
          sizeBytes: new TextEncoder().encode(content).byteLength,
          modifiedAt: Date.now(),
        }
      }),
    [draftFiles, dirty],
  )

  const dirtyCount = Object.keys(dirty).length + (structDirty ? 1 : 0)

  const save = useCallback(async (): Promise<boolean> => {
    if (readonly || conflict.status === 'submitting') return false
    const flightRef = `${skillId}:${Date.now()}:${flightCounter++}`
    if (isFlightActive(conflict, flightRef)) return false
    setConflict((prev) => beginSubmit(prev, flightRef))
    setSaveError(null)
    try {
      const result = await ports.saveSkillFiles(skillId, filesForSave, baseRevision.current)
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
      setServerFiles(filesForSave)
      setDraftFiles(filesForSave)
      setDirty({})
      setStructDirty(false)
      setConflict((prev) => settleSubmit(prev, true))
      return true
    } catch {
      setConflict((prev) => settleSubmit(prev, false))
      setSaveError('save_failed')
      return false
    }
  }, [readonly, ports, skillId, filesForSave, conflict.status])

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
    () => draftFiles.find((file) => file.path === activePath) ?? null,
    [draftFiles, activePath],
  )
  const activeContent = activeFile === null ? '' : (dirty[activeFile.path] ?? activeFile.content)
  const activeLanguage = activeFile?.language ?? 'plaintext'

  return {
    skillId,
    skillName,
    isOwner,
    files: draftFiles,
    tabs,
    activePath,
    activeLanguage,
    dirty,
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
