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
  /** 正在处置的行；null 表示抽屉关闭。 */
  selected: AdminFeedbackRow | null
  draftStatus: string
  draftNote: string
  submitting: boolean
  notice: FeedbackInboxNotice | null
  setStatusFilter: (next: string) => void
  setKindFilter: (next: string) => void
  goPage: (next: number) => void
  openHandle: (row: AdminFeedbackRow) => void
  closeHandle: () => void
  setDraftStatus: (next: string) => void
  setDraftNote: (next: string) => void
  submit: () => void
  reload: () => void
}

/**
 * 用户反馈收件箱 hook（feedback 能力包管理端轴）：
 *
 * - 读轴：按 status / kind 筛选 + 分页读 `/admin/feedback`；读不到落 unavailable，
 *   不把「读不到」当成空收件箱；
 * - 处置：抽屉草稿（状态 + 备注）经 PATCH 提交，成功后半刷新列表（保持当前页与筛选，
 *   但列表以服务端为准——状态改动后可能不再匹配当前筛选，如实消失）；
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
  const [submitting, setSubmitting] = useState(false)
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

  const goPage = useCallback((next: number) => {
    setQuery((current) => (next === current.page ? current : { ...current, page: next }))
  }, [])

  const openHandle = useCallback((row: AdminFeedbackRow) => {
    setSelected(row)
    setDraftStatus(row.status)
    setDraftNote(row.admin_note ?? '')
    setNotice(null)
  }, [])

  const closeHandle = useCallback(() => {
    setSelected(null)
    setDraftStatus('')
    setDraftNote('')
  }, [])

  const submit = useCallback(() => {
    if (selected === null || submitting) return
    const id = selected.id
    setSubmitting(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.handleFeedback(id, { status: draftStatus, note: draftNote })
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
      setNotice({ tone: 'info', messageKey: 'admin.feedback.notice.updated' })
      await load(true)
    })()
  }, [draftNote, draftStatus, load, ports, selected, submitting])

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
    selected,
    draftStatus,
    draftNote,
    submitting,
    notice,
    setStatusFilter,
    setKindFilter,
    goPage,
    openHandle,
    closeHandle,
    setDraftStatus,
    setDraftNote,
    submit,
    reload,
  }
}
