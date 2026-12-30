import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { EmptyState } from '@/shared/ui/empty-state'
import { Input } from '@/shared/ui/input'
import { Notice, type NoticeTone } from '@/shared/ui/notice'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { Textarea } from '@/shared/ui/textarea'
import { formatBytes, formatStorageDate, isZeroTime } from '../model/format'
import {
  GRANT_DAYS_MAX,
  GRANT_GB_MAX,
  GRANT_NOTE_MAX,
  parseGrantDraft,
  type GrantFormError,
} from '../model/grant-form'
import { quotaStateView, type QuotaStateCode } from '../model/storage-quota-view'
import { useUserStorage } from '../hooks/use-user-storage'
import { StatCard } from './controls/stat-card'
import { StatusBadge } from './controls/status-badge'
import type { AdminPorts } from '../model/ports'
import type { AdminStorageGrantRow, AdminStorageGrantStatus } from '../model/types'

/**
 * 后台「用户存储」面板：按用户 ID 查看用量 / 有效额度 / 基础容量与额度账本，
 * 发放扩容、撤销生效额度。
 *
 * 数据经 `AdminPorts` 注入；未接通 / 分类化失败时保持空态外壳，不造假回执。
 * 本文件只做渲染；取数 / 动作状态收敛在 `useUserStorage`，表单归一在 `grant-form`。
 *
 * 传 `userId` 时为抽屉固定用户场景：按该用户自动取数，不渲染目标用户输入与查询按钮；
 * 不传则为独立查询场景（后台「用户存储」页），保留输入框与手动查询。
 */

const STATUS_LABEL_KEY: Record<AdminStorageGrantStatus, MessageKey> = {
  active: 'admin.userStorage.status.active',
  expired: 'admin.userStorage.status.expired',
  revoked: 'admin.userStorage.status.revoked',
  pending: 'admin.userStorage.status.pending',
}

const FORM_ERROR_KEY: Record<GrantFormError, MessageKey> = {
  invalidGb: 'admin.userStorage.form.error.invalidGb',
  invalidDays: 'admin.userStorage.form.error.invalidDays',
  invalidNote: 'admin.userStorage.form.error.invalidNote',
}

/** 概览状态档位 → 徽章语义色；状态码由 model 纯求值派生，不在这里重判规则。 */
const STATE_TONE: Record<QuotaStateCode, TagTone> = {
  unknown: 'default',
  ok: 'success',
  warn: 'warning',
  over_limit: 'warning',
  grace: 'danger',
  read_only: 'info',
}

const STATE_LABEL_KEY: Record<QuotaStateCode, MessageKey> = {
  unknown: 'admin.userStorage.state.unknown',
  ok: 'admin.userStorage.state.ok',
  warn: 'admin.userStorage.state.warn',
  over_limit: 'admin.userStorage.state.overLimit',
  grace: 'admin.userStorage.state.grace',
  read_only: 'admin.userStorage.state.readOnly',
}

/** 状态 → 通知文案；仅非正常档位落 Notice，参数由渲染期求值。 */
const STATE_NOTICE_KEY: Partial<Record<QuotaStateCode, MessageKey>> = {
  warn: 'admin.userStorage.notice.warn',
  over_limit: 'admin.userStorage.notice.overLimit',
  grace: 'admin.userStorage.notice.grace',
  read_only: 'admin.userStorage.notice.readOnly',
}

/** 来源展示：商品名优先；admin / payment 回落到本地来源文案，其余原样展示。 */
function sourceLabel(row: AdminStorageGrantRow, t: ReturnType<typeof useT>): string {
  if (row.productName.trim().length > 0) return row.productName
  if (row.source === 'admin') return t('admin.userStorage.source.admin')
  if (row.source === 'payment') return t('admin.userStorage.source.payment')
  return row.source
}

/** 有效期展示：无到期时间为永久；否则展示天数与到期时间。 */
function validityLabel(row: AdminStorageGrantRow, t: ReturnType<typeof useT>): string {
  if (isZeroTime(row.expiresAt)) return t('admin.userStorage.validity.permanent')
  return t('admin.userStorage.validity.term', {
    days: row.durationDays,
    date: formatStorageDate(row.expiresAt),
  })
}

export function UserStoragePanel(props: { ports: AdminPorts; userId?: string }) {
  const t = useT()
  const storage = useUserStorage(props.ports, { initialUserId: props.userId })
  const overview = storage.overview
  const view = overview === null ? null : quotaStateView(overview)
  const expiryLabel =
    overview === null || overview.nextExpiresAt === undefined || isZeroTime(overview.nextExpiresAt)
      ? '—'
      : formatStorageDate(overview.nextExpiresAt)
  const stateNotice = (() => {
    if (overview === null || view === null) return null
    const baseKey = STATE_NOTICE_KEY[view.code]
    if (baseKey === undefined) return null
    const hasSince = view.code === 'over_limit' && !isZeroTime(overview.overLimitSince ?? '')
    const key: MessageKey = hasSince ? 'admin.userStorage.notice.overLimitSince' : baseKey
    const params = hasSince ? { since: formatStorageDate(overview.overLimitSince ?? '') } : undefined
    const tone: NoticeTone = view.code === 'grace' ? 'danger' : view.code === 'read_only' ? 'info' : 'warning'
    return { tone, key, params }
  })()
  const fixedUser = props.userId !== undefined

  const [gb, setGb] = useState('10')
  const [days, setDays] = useState('30')
  const [note, setNote] = useState('')
  const [referenceKey, setReferenceKey] = useState('')
  const [formError, setFormError] = useState<GrantFormError | null>(null)

  const onSubmit = () => {
    const result = parseGrantDraft({ gb, days, note, referenceKey })
    if (result.error !== null || result.draft === null) {
      setFormError(result.error)
      return
    }
    setFormError(null)
    void storage.issue(result.draft)
  }

  const pending = storage.pendingRevoke

  return (
    <div className="flex flex-col gap-4">
      {fixedUser ? null : (
        <div className="flex flex-wrap items-center gap-2">
          <Input
            value={storage.userId}
            onChange={(event) => storage.setUserId(event.target.value)}
            placeholder={t('admin.userStorage.targetUser.placeholder')}
            aria-label={t('admin.userStorage.targetUser.label')}
            className="max-w-64"
          />
          <Button
            variant="default"
            size="md"
            disabled={storage.loading || storage.userId.trim().length === 0}
            onClick={() => void storage.load(storage.userId)}
          >
            {t('admin.userStorage.targetUser.query')}
          </Button>
        </div>
      )}

      {storage.loadFailed ? (
        <Notice tone="danger">{t('admin.userStorage.overview.loadFailed')}</Notice>
      ) : null}
      {storage.notice ? (
        <Notice tone={storage.notice.tone}>
          {t(storage.notice.messageKey, storage.notice.params)}
          {storage.notice.detail ? ` · ${storage.notice.detail}` : ''}
        </Notice>
      ) : null}

      {storage.overview === null && !storage.loadFailed ? (
        <EmptyState
          variant="prominent"
          title={t('admin.common.emptyTitle')}
          description={t('admin.userStorage.overview.empty')}
        />
      ) : null}

      {overview !== null && view !== null ? (
        <>
          <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
            <div className="flex flex-wrap items-center gap-3">
              {view.code === 'unknown' ? (
                <span role="status" className="min-w-32 flex-1 text-caption text-muted">
                  {t('admin.userStorage.overview.unknown')}
                </span>
              ) : (
                <div
                  role="progressbar"
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={view.percent}
                  aria-label={t('admin.userStorage.stats.used')}
                  className="h-1 min-w-32 flex-1 overflow-hidden rounded-full bg-control-surface"
                >
                  <div
                    className={
                      view.code === 'over_limit' || view.code === 'grace'
                        ? 'h-full rounded-full bg-danger'
                        : view.code === 'warn'
                          ? 'h-full rounded-full bg-warning'
                          : 'h-full rounded-full bg-accent'
                    }
                    style={{ width: `${view.percent}%` }}
                  />
                </div>
              )}
              <Tag tone={STATE_TONE[view.code]}>{t(STATE_LABEL_KEY[view.code])}</Tag>
            </div>
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <StatCard label={t('admin.userStorage.stats.used')} value={formatBytes(overview.usedBytes)} />
              <StatCard label={t('admin.userStorage.stats.remaining')} value={formatBytes(view.remainingBytes)} />
              <StatCard label={t('admin.userStorage.stats.effective')} value={formatBytes(overview.effectiveBytes)} />
              <StatCard label={t('admin.userStorage.stats.base')} value={formatBytes(overview.baseBytes)} />
              <StatCard label={t('admin.userStorage.stats.reserved')} value={formatBytes(overview.reservedBytes)} />
              <StatCard label={t('admin.userStorage.stats.purchased')} value={formatBytes(overview.purchasedBytes)} />
              <StatCard label={t('admin.userStorage.stats.nextExpiresAt')} value={expiryLabel} />
            </div>
            {stateNotice ? (
              <Notice tone={stateNotice.tone}>{t(stateNotice.key, stateNotice.params)}</Notice>
            ) : null}
          </div>

          <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
            <p className="text-caption font-semibold text-muted">{t('admin.userStorage.form.title')}</p>
            <div className="flex flex-wrap items-center gap-3">
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.userStorage.form.gb')}</span>
                <Input
                  value={gb}
                  onChange={(event) => setGb(event.target.value)}
                  inputMode="numeric"
                  aria-label={t('admin.userStorage.form.gb')}
                  className="w-32"
                />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.userStorage.form.days')}</span>
                <Input
                  value={days}
                  onChange={(event) => setDays(event.target.value)}
                  inputMode="numeric"
                  aria-label={t('admin.userStorage.form.days')}
                  className="w-32"
                />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.userStorage.form.note')}</span>
                <Input
                  value={note}
                  onChange={(event) => setNote(event.target.value)}
                  maxLength={GRANT_NOTE_MAX}
                  aria-label={t('admin.userStorage.form.note')}
                  className="w-56"
                />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.userStorage.form.referenceKey')}</span>
                <Input
                  value={referenceKey}
                  onChange={(event) => setReferenceKey(event.target.value)}
                  aria-label={t('admin.userStorage.form.referenceKey')}
                  className="w-56"
                />
              </label>
              <Button variant="default" size="md" disabled={storage.submitting} onClick={onSubmit}>
                {t('admin.userStorage.form.submit')}
              </Button>
            </div>
            <p className="text-caption text-muted">{t('admin.userStorage.form.daysHint')}</p>
            {formError !== null ? (
              <Notice tone="danger">{t(FORM_ERROR_KEY[formError])}</Notice>
            ) : null}
          </div>

          <div className="overflow-x-auto rounded-md border border-line bg-surface">
            <table className="w-full border-collapse text-ui">
              <thead>
                <tr className="border-b border-line bg-raised">
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                    {t('admin.userStorage.column.startsAt')}
                  </th>
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                    {t('admin.userStorage.column.source')}
                  </th>
                  <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                    {t('admin.userStorage.column.bytes')}
                  </th>
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                    {t('admin.userStorage.column.validity')}
                  </th>
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                    {t('admin.userStorage.column.status')}
                  </th>
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                    {t('admin.userStorage.column.note')}
                  </th>
                  <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                    {t('admin.userStorage.column.actions')}
                  </th>
                </tr>
              </thead>
              <tbody>
                {overview.grants.length === 0 ? (
                  <tr>
                    <td colSpan={7} className="px-3 py-8 text-center text-caption text-muted">
                      {t('admin.common.emptyHint')}
                    </td>
                  </tr>
                ) : (
                  overview.grants.map((row) => {
                    const noteText = row.revokeReason.trim().length > 0
                      ? t('admin.userStorage.note.revoked', { reason: row.revokeReason.trim() })
                      : row.note.trim() || '—'
                    return (
                      <tr key={row.id} className="h-11 border-b border-line last:border-b-0 hover:bg-raised">
                        <td className="px-3 py-2 text-fg">{formatStorageDate(row.startsAt)}</td>
                        <td className="max-w-40 truncate px-3 py-2 text-fg">{sourceLabel(row, t)}</td>
                        <td className="px-3 py-2 text-right text-fg">+{formatBytes(row.bytes)}</td>
                        <td className="px-3 py-2 text-fg">{validityLabel(row, t)}</td>
                        <td className="px-3 py-2">
                          <StatusBadge status={t(STATUS_LABEL_KEY[row.status])} />
                        </td>
                        <td className="max-w-56 truncate px-3 py-2 text-fg">{noteText}</td>
                        <td className="px-3 py-2 text-right">
                          {row.status === 'active' ? (
                            <Button variant="danger" size="sm" onClick={() => storage.openRevoke(row)}>
                              {t('admin.userStorage.revoke.confirm')}
                            </Button>
                          ) : null}
                        </td>
                      </tr>
                    )
                  })
                )}
              </tbody>
            </table>
          </div>
        </>
      ) : null}

      <ConfirmDialog
        open={pending !== null}
        title={t('admin.userStorage.revoke.title')}
        description={t('admin.userStorage.revoke.description')}
        confirmLabel={t('admin.userStorage.revoke.confirm')}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={() => void storage.confirmRevoke()}
        onCancel={storage.cancelRevoke}
      >
        <div className="flex flex-col gap-2 px-4 pb-4">
          <Textarea
            rows={3}
            maxLength={GRANT_NOTE_MAX}
            value={pending?.reason ?? ''}
            onChange={(event) => storage.setRevokeReason(event.target.value)}
            placeholder={t('admin.userStorage.revoke.reasonPlaceholder')}
            aria-label={t('admin.userStorage.revoke.reasonLabel')}
          />
        </div>
      </ConfirmDialog>
    </div>
  )
}
