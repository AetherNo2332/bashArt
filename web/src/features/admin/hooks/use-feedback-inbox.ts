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

export interface FeedbackInboxController {
  status: LoadStatus
  rows: AdminFeedbackRow[]
  total: number
  page: number
  pageSize: number
  /** 当前筛选（'' = 全部），与 query 同源。 */
  statusFilter: string
  kindFilter: string
  /** 搜索输入框草稿（点搜索或回车后写入 query.keyword）。 */
  keywordInput: string
  /** 当前生效关键字（'' = 不过滤）。 */
  keywordFilter: string
  /** 正在处置的行；null 表示抽屉关闭。 */
  selected: AdminFeedbackRow | null
  draftStatus: string
  draftNote: string
  draftReply: string
  submitting: boolean
  /** 正在确认删除的行；null 表示确认弹窗关闭。 */
  deleteTarget: AdminFeedbackRow | null
  deleting: boolean
  notice: FeedbackInboxNotice | null
  setStatusFilter: (next: string) => void
  setKindFilter: (next: string) => void
  setKeywordInput: (next: string) => void
  applyKeyword: () => void
  goPage: (next: number) => void
  openHandle: (row: AdminFeedbackRow) => void
  closeHandle: () => void
  setDraftStatus: (next: string) => void
  setDraftNote: (next: string) => void
  setDraftReply: (next: string) => void
  submit: () => void
  openDelete: (row: AdminFeedbackRow) => void
  closeDelete: () => void
  confirmDelete: () => void
  reload: () => void
}

/**
 * 用户反馈收件箱 hook（feedback 能力包管理端轴）：
 *
 * - 读轴：按 status / kind / keyword 筛选 + 分页读 `/admin/feedback`；读不到落 unavailable，
 *   不把「读不到」当成空收件箱；
 * - 处置：抽屉草稿（状态 + 内部备注 + 用户可见答复）经 PATCH 提交，成功后半刷新列表；
 * - 删除：确认后经 DELETE 硬删除并刷新列表；
 * - 附件只作为只读资源 id 展示，不拉取素材 URL、不做下载。
 */
export function useFeedbackInbox(ports: AdminPorts): FeedbackInboxController {
  const [status, setStatus] = useState<LoadStatus>('loading')
  const [query, setQuery] = useState<AdminFeedbackQuery>(() => emptyFeedbackQuery())
  const [keywordInput, setKeywordInput] = useState('')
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

  const applyKeyword = useCallback(() => {
    const trimmed = keywordInput.trim()
    setQuery((current) => ({ ...current, page: 1, keyword: trimmed }))
  }, [keywordInput])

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

  const openDelete = useCallback((row: AdminFeedbackRow) => {
    setDeleteTarget(row)
    setNotice(null)
  }, [])

  const closeDelete = useCallback(() => {
    if (deleting) return
    setDeleteTarget(null)
  }, [deleting])

  const confirmDelete = useCallback(() => {
    if (deleteTarget === null || deleting) return
    const id = deleteTarget.id
    setDeleting(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.deleteFeedback(id)
      } catch {
        if (!aliveRef.current) return
        setDeleting(false)
        setNotice({ tone: 'danger', messageKey: 'admin.feedback.notice.deleteFailed' })
        return
      }
      if (!aliveRef.current) return
      setDeleting(false)
      if (!result.ok) {
        setNotice({
          tone: result.kind === 'forbidden' ? 'warning' : 'danger',
          messageKey:
            result.kind === 'forbidden'
              ? 'admin.feedback.notice.forbidden'
              : 'admin.feedback.notice.deleteFailed',
          detail: result.message,
        })
        return
      }
      setDeleteTarget(null)
      setNotice({ tone: 'info', messageKey: 'admin.feedback.notice.deleted' })
      await load(true)
    })()
  }, [deleteTarget, deleting, load, ports])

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
    keywordInput,
    keywordFilter: query.keyword,
    selected,
    draftStatus,
    draftNote,
    draftReply,
    submitting,
    deleteTarget,
    deleting,
    notice,
    setStatusFilter,
    setKindFilter,
    setKeywordInput,
    applyKeyword,
    goPage,
    openHandle,
    closeHandle,
    setDraftStatus,
    setDraftNote,
    setDraftReply,
    submit,
    openDelete,
    closeDelete,
    confirmDelete,
    reload,
  }
}
