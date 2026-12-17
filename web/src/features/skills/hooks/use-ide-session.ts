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
  files: SkillPackageFile[]
  tabs: IdeTab[]
  activePath: string | null
  dirty: Record<string, string>
  dirtyCount: number
  view: IdeViewMode
  explorerOpen: boolean
  explorerWidth: number
  conflict: ConflictState
  loading: boolean
  readonly: boolean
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

/** 飞行引用计数器：避免依赖 crypto.randomUUID（守卫 G4），进程内单调递增。 */
let flightCounter = 0

/**
 * 工作台 IDE 会话：文件清单 / 标签页 / 脏检查 / 视图切换 / 冲突状态机本地持有，
 * 读写经端口。端口未接入时整页只读外壳；保存走乐观并发 + flight ref 防重复提交，
 * 冲突三项动作（采用服务端 / 保留草稿 / 导出草稿）由 model 状态机推导。
 */
export function useIdeSession(ports: SkillsPorts, skillId: string): IdeSession {
  const [files, setFiles] = useState<SkillPackageFile[]>([])
  const [tabs, setTabs] = useState<IdeTab[]>([])
  const [activePath, setActivePath] = useState<string | null>(null)
  const [dirty, setDirty] = useState<Record<string, string>>({})
  const [view, setView] = useState<IdeViewMode>('edit')
  const [explorerOpen, setExplorerOpen] = useState(true)
  const [explorerWidth, setExplorerWidthState] = useState(280)
  const [conflict, setConflict] = useState<ConflictState>(initialConflictState())
  const [loading, setLoading] = useState(false)
  const [quickOpenSignal, setQuickOpenSignal] = useState(0)
  const baseRevision = useRef<string>('')

  const readonly = !ports.available

  const reload = useCallback(() => {
    let alive = true
    setLoading(true)
    ports
      .readSkillFiles(skillId)
      .then((fileList) => {
        if (!alive) return
        setFiles(fileList)
        setTabs(fileList.slice(0, 1).map((file) => ({ path: file.path, pinned: false })))
        setActivePath(fileList[0]?.path ?? null)
        setDirty({})
        setConflict(initialConflictState())
      })
      .catch(() => undefined)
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
    setDirty((prev) => ({ ...prev, [path]: content }))
  }, [])

  const discardFile = useCallback((path: string) => {
    setDirty((prev) => {
      const next = { ...prev }
      delete next[path]
      return next
    })
  }, [])

  const discardAll = useCallback(() => setDirty({}), [])

  const requestResolution = useCallback((resolution: ConflictResolution) => {
    setConflict((prev) => requestConfirm(prev, resolution))
  }, [])

  const cancelResolution = useCallback(() => setConflict(dismissConflict()), [])

  const filesForSave = useMemo(
    () =>
      files.map((file) => ({
        ...file,
        content: dirty[file.path] ?? file.content,
        modifiedAt: Date.now(),
      })),
    [files, dirty],
  )

  const save = useCallback(async (): Promise<boolean> => {
    if (conflict.status === 'submitting') return false
    const flightRef = `${skillId}:${Date.now()}:${flightCounter++}`
    if (isFlightActive(conflict, flightRef)) return false
    setConflict((prev) => beginSubmit(prev, flightRef))
    try {
      const result = await ports.saveSkillFiles(skillId, filesForSave, baseRevision.current)
      if (result === null) {
        setConflict((prev) => settleSubmit(prev, false))
        return false
      }
      if (result.conflict) {
        setConflict((prev) => detectConflict(prev, 'revision_conflict'))
        return false
      }
      baseRevision.current = result.revision
      setDirty({})
      setConflict((prev) => settleSubmit(prev, true))
      return true
    } catch {
      setConflict((prev) => settleSubmit(prev, false))
      return false
    }
  }, [ports, skillId, filesForSave, conflict.status])

  const adoptServer = useCallback(() => {
    reload()
  }, [reload])

  const exportDraft = useCallback((): SkillPackageFile[] => filesForSave, [filesForSave])

  // 快捷键：Mod+S 保存 / Mod+P 快速打开 / Mod+B 资源管理器。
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
    () => files.find((file) => file.path === activePath) ?? null,
    [files, activePath],
  )
  const activeContent = activeFile === null ? '' : (dirty[activeFile.path] ?? activeFile.content)
  const dirtyCount = Object.keys(dirty).length

  return {
    skillId,
    files,
    tabs,
    activePath,
    dirty,
    dirtyCount,
    view,
    explorerOpen,
    explorerWidth,
    conflict,
    loading,
    readonly,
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
    discardFile,
    discardAll,
    requestResolution,
    cancelResolution,
    save,
    adoptServer,
    exportDraft,
  }
}
