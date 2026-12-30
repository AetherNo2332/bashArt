import { useCallback, useEffect, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { failureOf, formatFailure } from '../model/action'
import type { AdminPorts } from '../model/ports'
import type {
  AdminStorageGrantDraft,
  AdminStorageGrantRow,
  AdminStorageOverviewView,
} from '../model/types'

/**
 * 后台「用户存储」面板的取数 / 动作 hook。
 *
 * - 读轴：按用户 ID 拉取用量概览与账本；未接通 / 失败落 `loadFailed`，不造假空账本；
 * - 写轴：发放 / 撤销额度经注入的 `AdminPorts` 调用，分类化回执归一为成功 / 失败 Notice；
 *   不在这里重算单价、权限或账本规则；
 * - 撤销二次确认状态收敛在本 hook；理由必填由前端先拦截，后端分类原因如实附带；
 * - `initialUserId` 用于抽屉固定用户场景：进入即按该用户自动取数，不另开目标用户输入。
 */

export interface UserStorageNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  params?: Record<string, string | number>
  /** 分类化后端原因（可选），渲染期附在文案后。 */
  detail?: string
}

export interface PendingRevoke {
  row: AdminStorageGrantRow
  reason: string
  submitting: boolean
}

export function useUserStorage(ports: AdminPorts, options?: { initialUserId?: string }) {
  const fixedUserId = options?.initialUserId
  const [userId, setUserId] = useState(fixedUserId ?? '')
  const [overview, setOverview] = useState<AdminStorageOverviewView | null>(null)
  const [loading, setLoading] = useState(false)
  const [loadFailed, setLoadFailed] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [notice, setNotice] = useState<UserStorageNotice | null>(null)
  const [pendingRevoke, setPendingRevoke] = useState<PendingRevoke | null>(null)

  /** 重读概览；不清空既有回执（写成功后的刷新保留成功提示）。 */
  const refresh = useCallback(
    async (target: string) => {
      const trimmed = target.trim()
      if (trimmed.length === 0) return
      setLoading(true)
      setLoadFailed(false)
      try {
        const result = await ports.getUserStorageOverview(trimmed)
        if (result === null) {
          setOverview(null)
          setLoadFailed(true)
        } else {
          setOverview(result)
        }
      } catch {
        setOverview(null)
        setLoadFailed(true)
      } finally {
        setLoading(false)
      }
    },
    [ports],
  )

  /** 管理员主动查询：先清掉过期回执，再重读概览。 */
  const load = useCallback(
    async (target: string) => {
      setNotice(null)
      await refresh(target)
    },
    [refresh],
  )

  /** 固定用户场景：进入即按注入的用户 ID 自动取数。 */
  useEffect(() => {
    if (fixedUserId === undefined) return
    const target = fixedUserId.trim()
    if (target.length === 0) return
    void load(target)
  }, [fixedUserId, load])

  const issue = useCallback(
    async (draft: AdminStorageGrantDraft) => {
      const target = userId.trim()
      if (target.length === 0 || submitting) return
      setSubmitting(true)
      setNotice(null)
      let result
      try {
        result = await ports.issueUserStorageGrant(target, draft)
      } catch (err) {
        setSubmitting(false)
        setNotice({
          tone: 'danger',
          messageKey: 'admin.userStorage.grant.failed',
          detail: formatFailure(failureOf(err)),
        })
        return
      }
      setSubmitting(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.userStorage.grant.done' })
        void refresh(target)
      } else {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.userStorage.grant.failed',
          detail: result.message,
        })
      }
    },
    [ports, userId, submitting, refresh],
  )

  const openRevoke = useCallback((row: AdminStorageGrantRow) => {
    setPendingRevoke({ row, reason: '', submitting: false })
  }, [])

  const setRevokeReason = useCallback((reason: string) => {
    setPendingRevoke((current) => (current === null ? current : { ...current, reason }))
  }, [])

  const cancelRevoke = useCallback(() => setPendingRevoke(null), [])

  const confirmRevoke = useCallback(async () => {
    if (pendingRevoke === null || pendingRevoke.submitting) return
    const reason = pendingRevoke.reason.trim()
    if (reason.length === 0) {
      setNotice({ tone: 'danger', messageKey: 'admin.userStorage.revoke.error.reasonRequired' })
      return
    }
    setPendingRevoke({ ...pendingRevoke, submitting: true })
    let result
    try {
      result = await ports.revokeUserStorageGrant(userId.trim(), pendingRevoke.row.id, reason)
    } catch (err) {
      setPendingRevoke((current) => (current === null ? current : { ...current, submitting: false }))
      setNotice({
        tone: 'danger',
        messageKey: 'admin.userStorage.revoke.failed',
        detail: formatFailure(failureOf(err)),
      })
      return
    }
    if (result.ok) {
      setPendingRevoke(null)
      setNotice({ tone: 'info', messageKey: 'admin.userStorage.revoke.done' })
      void refresh(userId.trim())
    } else {
      setPendingRevoke((current) => (current === null ? current : { ...current, submitting: false }))
      setNotice({
        tone: 'danger',
        messageKey: 'admin.userStorage.revoke.failed',
        detail: result.message,
      })
    }
  }, [pendingRevoke, ports, userId, refresh])

  return {
    userId,
    setUserId,
    overview,
    loading,
    loadFailed,
    submitting,
    notice,
    pendingRevoke,
    load,
    issue,
    openRevoke,
    setRevokeReason,
    cancelRevoke,
    confirmRevoke,
  }
}
