import { useCallback, useEffect, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { failureOf, formatFailure, rowRevision } from '../model/action'
import type { AdminPorts } from '../model/ports'
import type { AdminRow, AdminSkillStatus } from '../model/types'

/**
 * 后台「技能管理」列表面板 hook：搜索 / 状态筛选 / 启停（CAS）/ 删除二次确认。
 */

export interface SkillsNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  detail?: string
}

const SKILLS_PAGE_SIZE = 50

export function useSkillsAdmin(ports: AdminPorts) {
  const [keyword, setKeyword] = useState('')
  const [appliedKeyword, setAppliedKeyword] = useState('')
  const [statusFilter, setStatusFilter] = useState<string>('')
  const [rows, setRows] = useState<AdminRow[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [loadFailed, setLoadFailed] = useState(false)
  const [submittingId, setSubmittingId] = useState<string | null>(null)
  const [pendingDelete, setPendingDelete] = useState<AdminRow | null>(null)
  const [notice, setNotice] = useState<SkillsNotice | null>(null)
  const [reloadTick, setReloadTick] = useState(0)

  const reload = useCallback(() => setReloadTick((tick) => tick + 1), [])

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    setLoadFailed(false)
    ports
      .listSkills({
        keyword: appliedKeyword.trim() || undefined,
        status: (statusFilter || undefined) as AdminSkillStatus | undefined,
        page: 1,
        pageSize: SKILLS_PAGE_SIZE,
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
  }, [ports, appliedKeyword, statusFilter, reloadTick])

  const applySearch = useCallback(() => setAppliedKeyword(keyword), [keyword])

  const toggleStatus = useCallback(
    async (row: AdminRow) => {
      const id = String(row.id ?? '')
      if (!id || submittingId !== null) return
      const nextStatus: AdminSkillStatus = row.status === 'published' ? 'disabled' : 'published'
      const revision = rowRevision(row)
      setSubmittingId(id)
      setNotice(null)
      try {
        const result = await ports.updateAdminSkillStatus(
          id,
          nextStatus,
          revision > 0 ? revision : undefined,
        )
        if (result.ok) {
          setNotice({ tone: 'info', messageKey: 'admin.skills.notice.statusUpdated' })
          reload()
        } else if (result.kind === 'conflict') {
          setNotice({
            tone: 'warning',
            messageKey: 'admin.skills.notice.conflict',
            detail: result.message || undefined,
          })
        } else {
          setNotice({
            tone: 'danger',
            messageKey: 'admin.skills.notice.statusFailed',
            detail: formatFailure(result),
          })
        }
      } catch (err) {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.skills.notice.statusFailed',
          detail: formatFailure(failureOf(err)),
        })
      } finally {
        setSubmittingId(null)
      }
    },
    [ports, submittingId, reload],
  )

  const confirmDelete = useCallback(async () => {
    if (pendingDelete === null || submittingId !== null) return
    const id = String(pendingDelete.id ?? '')
    setSubmittingId(id)
    setNotice(null)
    try {
      const result = await ports.deleteAdminSkill(id)
      setPendingDelete(null)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.skills.notice.deleted' })
        reload()
      } else {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.skills.notice.deleteFailed',
          detail: formatFailure(result),
        })
      }
    } catch (err) {
      setPendingDelete(null)
      setNotice({
        tone: 'danger',
        messageKey: 'admin.skills.notice.deleteFailed',
        detail: formatFailure(failureOf(err)),
      })
    } finally {
      setSubmittingId(null)
    }
  }, [pendingDelete, submittingId, ports, reload])

  return {
    keyword,
    setKeyword,
    applySearch,
    statusFilter,
    setStatusFilter,
    rows,
    total,
    loading,
    loadFailed,
    submittingId,
    pendingDelete,
    setPendingDelete,
    notice,
    toggleStatus,
    confirmDelete,
    reload,
  }
}
