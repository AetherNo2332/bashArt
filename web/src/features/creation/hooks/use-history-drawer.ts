import { useCallback, useEffect, useMemo, useState } from 'react'
import type { CreationPorts } from '../model/ports'
import { groupHistory, searchHistory, sortHistory } from '../model/history'
import type { ConversationSummary, HistoryGroup } from '../model/types'

/**
 * 会话历史抽屉状态：搜索 / 分组展示 / 重命名 / 删除确认 / 导出。
 * 历史读模型（B-06）未接入前端口返回空数组；写动作返回 false / null，视图标注缺口。
 */
export interface HistoryDrawerApi {
  open: boolean
  keyword: string
  entries: ConversationSummary[]
  groups: HistoryGroup[]
  renameTarget: ConversationSummary | null
  renameTitle: string
  deleteTarget: ConversationSummary | null
  exportBusyId: string | null
  setOpen: (open: boolean) => void
  setKeyword: (keyword: string) => void
  startRename: (entry: ConversationSummary) => void
  setRenameTitle: (title: string) => void
  cancelRename: () => void
  confirmRename: () => Promise<void>
  requestDelete: (entry: ConversationSummary) => void
  cancelDelete: () => void
  confirmDelete: () => Promise<void>
  exportEntry: (entry: ConversationSummary) => Promise<string | null>
}

export function useHistoryDrawer(ports: CreationPorts): HistoryDrawerApi {
  const [open, setOpen] = useState(false)
  const [keyword, setKeyword] = useState('')
  const [entries, setEntries] = useState<ConversationSummary[]>([])
  const [renameTarget, setRenameTarget] = useState<ConversationSummary | null>(null)
  const [renameTitle, patchRenameTitle] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<ConversationSummary | null>(null)
  const [exportBusyId, setExportBusyId] = useState<string | null>(null)

  // 抽屉打开时拉取历史；端口不可用保持空态。
  useEffect(() => {
    if (!open) return
    let alive = true
    void ports
      .listHistory()
      .then((list) => {
        if (alive) setEntries(list)
      })
      .catch(() => {
        if (alive) setEntries([])
      })
    return () => {
      alive = false
    }
  }, [ports, open])

  const filtered = useMemo(() => searchHistory(sortHistory(entries), keyword), [entries, keyword])
  const groups = useMemo(() => groupHistory(filtered), [filtered])

  const startRename = useCallback((entry: ConversationSummary) => {
    setRenameTarget(entry)
    patchRenameTitle(entry.title)
  }, [])

  const setRenameTitle = useCallback((title: string) => {
    patchRenameTitle(title)
  }, [])

  const cancelRename = useCallback(() => {
    setRenameTarget(null)
  }, [])

  const confirmRename = useCallback(async () => {
    if (!renameTarget) return
    await ports.renameConversation(renameTarget.id, renameTitle.trim())
    setRenameTarget(null)
  }, [ports, renameTarget, renameTitle])

  const requestDelete = useCallback((entry: ConversationSummary) => {
    setDeleteTarget(entry)
  }, [])

  const cancelDelete = useCallback(() => {
    setDeleteTarget(null)
  }, [])

  const confirmDelete = useCallback(async () => {
    if (!deleteTarget) return
    await ports.deleteConversation(deleteTarget.id)
    setDeleteTarget(null)
  }, [ports, deleteTarget])

  const exportEntry = useCallback(
    async (entry: ConversationSummary): Promise<string | null> => {
      setExportBusyId(entry.id)
      try {
        return await ports.exportConversation(entry.id)
      } finally {
        setExportBusyId(null)
      }
    },
    [ports],
  )

  return {
    open,
    keyword,
    entries,
    groups,
    renameTarget,
    renameTitle,
    deleteTarget,
    exportBusyId,
    setOpen,
    setKeyword,
    startRename,
    setRenameTitle,
    cancelRename,
    confirmRename,
    requestDelete,
    cancelDelete,
    confirmDelete,
    exportEntry,
  }
}
