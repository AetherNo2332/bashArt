import { useCallback, useEffect, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { failureOf, formatFailure } from '../model/action'
import type { AdminPorts } from '../model/ports'
import type {
  AdminFeedbackItem,
  AdminFeedbackStatus,
  AdminRow,
} from '../model/types'

/**
 * 后台「反馈收件箱」面板的取数 / 分诊动作 hook。
 *
 * - 读轴：按 status / category / keyword 拉取列表，点击行调用 `getFeedback` 读最新详情；
 * - 写轴：更新状态 / 回复、归档、删除经注入的 `AdminPorts` 调用；
 *   CAS 冲突（`kind === 'conflict'`，409）显式落冲突文案，不吞、不伪造成功。
 */

export interface FeedbackNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  detail?: string
}

export type FeedbackConfirmAction =
  | { type: 'archive'; item: AdminFeedbackItem }
  | { type: 'delete'; item: AdminFeedbackItem }
  | null

const FEEDBACK_PAGE_SIZE = 50

export function useFeedbacks(ports: AdminPorts) {
  const [statusFilter, setStatusFilter] = useState<string>('')
  const [categoryFilter, setCategoryFilter] = useState<string>('')
  const [keyword, setKeyword] = useState('')
  const [appliedKeyword, setAppliedKeyword] = useState('')
  const [rows, setRows] = useState<AdminRow[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [loadFailed, setLoadFailed] = useState(false)
  const [notice, setNotice] = useState<FeedbackNotice | null>(null)
  const [selected, setSelected] = useState<AdminFeedbackItem | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [draftStatus, setDraftStatus] = useState<AdminFeedbackStatus>('open')
  const [draftReply, setDraftReply] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [confirm, setConfirm] = useState<FeedbackConfirmAction>(null)
  const [reloadTick, setReloadTick] = useState(0)

  const reloadList = useCallback(() => setReloadTick((tick) => tick + 1), [])

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    setLoadFailed(false)
    ports
      .listFeedbacks({
        status: (statusFilter || undefined) as AdminFeedbackStatus | undefined,
        category: categoryFilter || undefined,
        keyword: appliedKeyword.trim() || undefined,
        page: 1,
        pageSize: FEEDBACK_PAGE_SIZE,
      })
      .then((page) => {
        if (cancelled) return
        if (page === null) {
          setRows([])
          setTotal(0)
          setLoadFailed(true)
        } else {
          setRows(page.rows)
          setTotal(page.total)
        }
        setLoading(false)
      })
      .catch(() => {
        if (cancelled) return
        setRows([])
        setTotal(0)
        setLoadFailed(true)
        setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [ports, statusFilter, categoryFilter, appliedKeyword, reloadTick])

  const syncSelected = useCallback((item: AdminFeedbackItem) => {
    setSelected(item)
    setDraftStatus(item.status === 'archived' ? 'resolved' : item.status)
    setDraftReply(item.adminReply)
  }, [])

  const openDetail = useCallback(
    async (feedbackId: string) => {
      setDetailLoading(true)
      setNotice(null)
      try {
        const item = await ports.getFeedback(feedbackId)
        if (item === null) {
          setNotice({ tone: 'danger', messageKey: 'admin.feedbacks.detail.loadFailed' })
        } else {
          syncSelected(item)
        }
      } catch (err) {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.feedbacks.detail.loadFailed',
          detail: formatFailure(failureOf(err)),
        })
      } finally {
        setDetailLoading(false)
      }
    },
    [ports, syncSelected],
  )

  const closeDetail = useCallback(() => {
    setSelected(null)
    setConfirm(null)
  }, [])

  const saveDetail = useCallback(async () => {
    if (selected === null || submitting || selected.status === 'archived') return
    setSubmitting(true)
    setNotice(null)
    try {
      const result = await ports.updateFeedback(
        selected.id,
        { status: draftStatus, adminReply: draftReply },
        selected.revision,
      )
      if (result.ok) {
        syncSelected(result.item)
        setNotice({ tone: 'info', messageKey: 'admin.feedbacks.notice.saved' })
        reloadList()
      } else if (result.kind === 'conflict') {
        setNotice({
          tone: 'warning',
          messageKey: 'admin.feedbacks.notice.conflict',
          detail: result.message || undefined,
        })
      } else {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.feedbacks.notice.saveFailed',
          detail: formatFailure(result),
        })
      }
    } catch (err) {
      setNotice({
        tone: 'danger',
        messageKey: 'admin.feedbacks.notice.saveFailed',
        detail: formatFailure(failureOf(err)),
      })
    } finally {
      setSubmitting(false)
    }
  }, [selected, submitting, ports, draftStatus, draftReply, syncSelected, reloadList])

  const executeConfirm = useCallback(async () => {
    if (confirm === null || submitting) return
    setSubmitting(true)
    setNotice(null)
    try {
      if (confirm.type === 'archive') {
        const result = await ports.archiveFeedback(confirm.item.id, confirm.item.revision)
        setConfirm(null)
        if (result.ok) {
          syncSelected(result.item)
          setNotice({ tone: 'info', messageKey: 'admin.feedbacks.notice.archived' })
          reloadList()
        } else if (result.kind === 'conflict') {
          setNotice({
            tone: 'warning',
            messageKey: 'admin.feedbacks.notice.conflict',
            detail: result.message || undefined,
          })
        } else {
          setNotice({
            tone: 'danger',
            messageKey: 'admin.feedbacks.notice.archiveFailed',
            detail: formatFailure(result),
          })
        }
      } else {
        const result = await ports.deleteFeedback(confirm.item.id)
        setConfirm(null)
        if (result.ok) {
          setSelected(null)
          setNotice({ tone: 'info', messageKey: 'admin.feedbacks.notice.deleted' })
          reloadList()
        } else {
          setNotice({
            tone: 'danger',
            messageKey: 'admin.feedbacks.notice.deleteFailed',
            detail: formatFailure(result),
          })
        }
      }
    } catch (err) {
      setConfirm(null)
      setNotice({
        tone: 'danger',
        messageKey:
          confirm.type === 'archive'
            ? 'admin.feedbacks.notice.archiveFailed'
            : 'admin.feedbacks.notice.deleteFailed',
        detail: formatFailure(failureOf(err)),
      })
    } finally {
      setSubmitting(false)
    }
  }, [confirm, submitting, ports, syncSelected, reloadList])

  const applySearch = useCallback(() => {
    setAppliedKeyword(keyword)
  }, [keyword])

  return {
    statusFilter,
    setStatusFilter,
    categoryFilter,
    setCategoryFilter,
    keyword,
    setKeyword,
    applySearch,
    rows,
    total,
    loading,
    loadFailed,
    notice,
    selected,
    detailLoading,
    draftStatus,
    setDraftStatus,
    draftReply,
    setDraftReply,
    submitting,
    confirm,
    setConfirm,
    openDetail,
    closeDetail,
    saveDetail,
    executeConfirm,
    reloadList,
  }
}
