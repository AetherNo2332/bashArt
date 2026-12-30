import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { emptyFeedbackQuery, filterValue } from '../model/feedback-query'
import type { AdminPorts } from '../model/ports'
import type { AdminFeedbackQuery, AdminFeedbackRow } from '../model/types'

/** 反馈收件箱 Notice 描述符；文案在渲染期经 t(messageKey) 求值，不落译文。 */
export interface FeedbackInboxNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  /** 分类化后端原因（可选），附在译文后展示。 */
  detail?: string
}

type LoadStatus = 'loading' | 'ready' | 'unavailable'

/** 本地派生的状态计数（按当前列表行统计，不造后端轴）。 */
export interface FeedbackStatusCounts {
  pending: number
  processing: number
  resolved: number
  closed: number
}

export interface FeedbackInboxController {
  status: LoadStatus
  rows: AdminFeedbackRow[]
  total: number
  page: number
  pageSize: number
  /** 当前筛选（'' = 全部），与 query 同源。 */
  statusFilter: string
  kindFilter: string
  keywordFilter: string
  /** 正在处置的行；null 表示抽屉关闭。 */
  selected: AdminFeedbackRow | null
  draftStatus: string
  draftNote: string
  draftReply: string
  submitting: boolean
  /** 待删除确认的行；null 表示确认对话框关闭。 */
  deleteTarget: AdminFeedbackRow | null
  deleting: boolean
  notice: FeedbackInboxNotice | null
  /** 当前列表行按状态的本地计数。 */
  counts: FeedbackStatusCounts
  setStatusFilter: (next: string) => void
  setKindFilter: (next: string) => void
  setKeywordFilter: (next: string) => void
  goPage: (next: number) => void
  openHandle: (row: AdminFeedbackRow) => void
  closeHandle: () => void
  setDraftStatus: (next: string) => void
  setDraftNote: (next: string) => void
  setDraftReply: (next: string) => void
  submit: () => void
  requestDelete: (row: AdminFeedbackRow) => void
  cancelDelete: () => void
  confirmDelete: () => void
  reload: () => void
}

/** 按当前列表行派生状态计数；词表外状态不计入任何桶。 */
function countByStatus(rows: AdminFeedbackRow[]): FeedbackStatusCounts {
  const counts: FeedbackStatusCounts = { pending: 0, processing: 0, resolved: 0, closed: 0 }
  for (const row of rows) {
    if (row.status in counts) counts[row.status as keyof FeedbackStatusCounts] += 1
  }
  return counts
}

/**
 * 用户反馈收件箱 hook（feedback 能力包管理端轴）：
 *
 * 读轴：按 status / kind / 关键字筛选 + 分页读 `/admin/feedback`；读不到落 unavailable，
 *   不把「读不到」当成空收件箱；
 * - 处置：抽屉草稿（状态 + 内部备注 + 可见回复）经 PATCH 提交，成功后半刷新列表
 *   （保持当前页与筛选，但列表以服务端为准——状态改动后可能不再匹配当前筛选，如实消失）；
 * - 删除：显式终态之后的硬删除（不可归档），二次确认后调可选删除轴；未接通不展示动作；
 * - 附件只作为只读资源 id 展示，不拉取素材 URL、不做下载。
 */
export function useFeedbackInbox(ports: AdminPorts): FeedbackInboxController {
  const [status, setStatus] = useState<LoadStatus>('loading')
  const [query, setQuery] = useState<AdminFeedbackQuery>(() => emptyFeedbackQuery())
  const [rows, setRows] = useState<AdminFeedbackRow[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [selected, setSelected] = useState<AdminFeedbackRow | null>(null)
  const [draftStatus, setDraftStatus] = useState('')
  const [draftNote, setDraftNote] = useState('')
  const [draftReply, setDraftReply] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<AdminFeedbackRow | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [notice, setNotice] = useState<FeedbackInboxNotice | null>(null)
  const aliveRef = useRef(true)

  useEffect(() => {
    // StrictMode 会挂载 → 清理 → 再挂载：每次挂载都要复位存活标记，
    // 否则首次清理置 false 后异步读轴结果全被丢弃，页面永久停在加载态。
    aliveRef.current = true
    return () => {
      aliveRef.current = false
    }
  }, [])

  const load = useCallback(
    async (keepRows: boolean) => {
      if (!keepRows) setStatus('loading')
      let result
      try {
        result = await ports.listFeedbacks(query)
      } catch {
        result = null
      }
      if (!aliveRef.current) return
      if (result === null) {
        setRows([])
        setTotal(0)
        setStatus('unavailable')
        return
      }
      setRows(result.items)
      setTotal(result.total)
      setPage(result.page)
      setStatus('ready')
    },
    [ports, query],
  )

  useEffect(() => {
    void load(false)
  }, [load])

  const setStatusFilter = useCallback((next: string) => {
    setQuery((current) => ({ ...current, page: 1, status: filterValue(next) }))
  }, [])

  const setKindFilter = useCallback((next: string) => {
    setQuery((current) => ({ ...current, page: 1, kind: filterValue(next) }))
  }, [])

  const setKeywordFilter = useCallback((next: string) => {
    setQuery((current) => ({ ...current, page: 1, keyword: filterValue(next) }))
  }, [])

  const goPage = useCallback((next: number) => {
    setQuery((current) => (next === current.page ? current : { ...current, page: next }))
  }, [])

  const openHandle = useCallback((row: AdminFeedbackRow) => {
    setSelected(row)
    setDraftStatus(row.status)
    setDraftNote(row.admin_note ?? '')
    setDraftReply(row.reply ?? '')
    setNotice(null)
  }, [])

  const closeHandle = useCallback(() => {
    setSelected(null)
    setDraftStatus('')
    setDraftNote('')
    setDraftReply('')
  }, [])

  const submit = useCallback(() => {
    if (selected === null || submitting) return
    const id = selected.id
    setSubmitting(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.handleFeedback(id, {
          status: draftStatus,
          note: draftNote,
          reply: draftReply,
        })
      } catch {
        if (!aliveRef.current) return
        setSubmitting(false)
        setNotice({ tone: 'danger', messageKey: 'admin.feedback.notice.failed' })
        return
      }
      if (!aliveRef.current) return
      setSubmitting(false)
      if (!result.ok) {
        setNotice({
          tone: result.kind === 'forbidden' ? 'warning' : 'danger',
          messageKey:
            result.kind === 'forbidden'
              ? 'admin.feedback.notice.forbidden'
              : 'admin.feedback.notice.failed',
          detail: result.message,
        })
        return
      }
      setSelected(null)
      setDraftStatus('')
      setDraftNote('')
      setDraftReply('')
      setNotice({ tone: 'info', messageKey: 'admin.feedback.notice.updated' })
      await load(true)
    })()
  }, [draftNote, draftReply, draftStatus, load, ports, selected, submitting])

  const requestDelete = useCallback((row: AdminFeedbackRow) => {
    setDeleteTarget(row)
    setNotice(null)
  }, [])

  const cancelDelete = useCallback(() => {
    setDeleteTarget(null)
    setDeleting(false)
  }, [])

  const confirmDelete = useCallback(() => {
    if (deleteTarget === null || deleting) return
    const id = deleteTarget.id
    const remove = ports.deleteFeedback
    if (typeof remove !== 'function') {
      setDeleteTarget(null)
      return
    }
    setDeleting(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await remove(id)
      } catch {
        if (!aliveRef.current) return
        setDeleting(false)
        setNotice({ tone: 'danger', messageKey: 'admin.feedback.notice.failed' })
        return
      }
      if (!aliveRef.current) return
      setDeleting(false)
      setDeleteTarget(null)
      if (!result.ok) {
        setNotice({
          tone: result.kind === 'forbidden' ? 'warning' : 'danger',
          messageKey:
            result.kind === 'forbidden'
              ? 'admin.feedback.notice.forbidden'
              : 'admin.feedback.notice.failed',
          detail: result.message,
        })
        return
      }
      setNotice({ tone: 'info', messageKey: 'admin.feedback.notice.deleted' })
      await load(true)
    })()
  }, [deleting, deleteTarget, load, ports])

  const reload = useCallback(() => {
    void load(false)
  }, [load])

  return {
    status,
    rows,
    total,
    page,
    pageSize: query.pageSize,
    statusFilter: query.status ?? '',
    kindFilter: query.kind ?? '',
    keywordFilter: query.keyword ?? '',
    selected,
    draftStatus,
    draftNote,
    draftReply,
    submitting,
    deleteTarget,
    deleting,
    notice,
    counts: countByStatus(rows),
    setStatusFilter,
    setKindFilter,
    setKeywordFilter,
    goPage,
    openHandle,
    closeHandle,
    setDraftStatus,
    setDraftNote,
    setDraftReply,
    submit,
    requestDelete,
    cancelDelete,
    confirmDelete,
    reload,
  }
}
