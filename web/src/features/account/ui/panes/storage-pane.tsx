import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { Tag, type TagTone } from '@/shared/ui/tag'
import {
  formatBytes,
  formatStorageDateTime,
  remainingQuotaBytes,
  usagePercent,
} from '../../model/format'
import { isStorageZeroTime, nextExpiresAt, purchasedBytes } from '../../model/storage-grant'
import type {
  AccountStorageGrantEntry,
  AccountStorageGrantStatus,
} from '../../model/types'
import { SettingsCard } from '../controls/settings-card'
import { OssConfigCard } from '../controls/oss-config-card'
import type { PaneProps } from './shared'

const STATUS_TONE: Record<AccountStorageGrantStatus, TagTone> = {
  active: 'success',
  pending: 'info',
  expired: 'default',
  revoked: 'danger',
}

const STATUS_LABEL_KEY: Record<AccountStorageGrantStatus, MessageKey> = {
  active: 'account.storage.status.active',
  pending: 'account.storage.status.pending',
  expired: 'account.storage.status.expired',
  revoked: 'account.storage.status.revoked',
}

/** 来源展示：商品名优先；admin / payment 回落到本地来源文案，其余原样展示。 */
function sourceLabel(row: AccountStorageGrantEntry, t: ReturnType<typeof useT>): string {
  if (row.productName.trim().length > 0) return row.productName
  if (row.source === 'admin') return t('account.storage.source.admin')
  if (row.source === 'payment') return t('account.storage.source.payment')
  return row.source
}

/** 有效期展示：无到期时间为永久；否则展示天数与到期时间。 */
function validityLabel(row: AccountStorageGrantEntry, t: ReturnType<typeof useT>): string {
  if (isStorageZeroTime(row.expiresAt)) return t('account.storage.validity.permanent')
  return t('account.storage.validity.term', {
    days: row.durationDays,
    date: formatStorageDateTime(row.expiresAt),
  })
}

/** 用量统计格：标签 + 投影值（字节 / 日期文本由调用方格式化）。 */
function UsageStat({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex flex-col gap-1 rounded-md border border-line-subtle bg-control-surface px-3 py-2">
      <span className="text-caption text-muted">{label}</span>
      <span className="text-heading font-semibold text-fg">{value}</span>
    </div>
  )
}

/**
 * 存储分组：本人用量 / 额度账本 + OSS 接入配置卡片。
 * 用量与账本经 `getStorageUsage` / `listStorageGrants` 端口投影；OSS 设置由专用卡片
 * 经自身 hook 加载；未接通或分类化失败时落空态 / 不可用提示，不造假用量与账本。
 */
export function StoragePane({ data, ports }: PaneProps) {
  const t = useT()
  const usage = data.storageUsage
  const grants = data.storageGrants

  const purchased = purchasedBytes(grants)
  const expiry = nextExpiresAt(grants)
  const effective = usage?.effectiveBytes ?? 0
  const used = usage?.usedBytes ?? 0
  const remaining = usage ? remainingQuotaBytes(usage.effectiveBytes, usage.usedBytes) : 0
  const percent = usage ? usagePercent(usage.usedBytes, usage.effectiveBytes) : 0
  const quotaKnown = usage !== null && effective > 0
  const expiryLabel = expiry
    ? formatStorageDateTime(expiry)
    : grants.length > 0
      ? t('account.storage.validity.permanent')
      : '—'

  return (
    <div className="flex flex-col gap-4">
      <SettingsCard title={t('account.storage.quotaTitle')} description={t('account.storage.quotaDescription')}>
        {usage === null ? (
          <Notice radius="lg" tone="info">{t('account.storage.quotaUnavailable')}</Notice>
        ) : (
          <div className="flex flex-col gap-3">
            <div className="flex items-center gap-3 rounded-md border border-line-subtle bg-control-surface px-3 py-2">
              {quotaKnown ? (
                <div
                  role="progressbar"
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={percent}
                  aria-label={t('account.storage.quotaUsage', {
                    used: formatBytes(used),
                    effective: formatBytes(effective),
                  })}
                  className="h-1 min-w-32 flex-1 overflow-hidden rounded-full bg-control-surface"
                >
                  <div
                    className={usage.overLimit ? 'h-full rounded-full bg-danger' : 'h-full rounded-full bg-accent'}
                    style={{ width: `${percent}%` }}
                  />
                </div>
              ) : (
                <span role="status" className="min-w-32 flex-1 text-caption text-muted">
                  {t('account.storage.quotaUnknown')}
                </span>
              )}
              <span className="shrink-0 text-caption text-muted">
                {t('account.storage.quotaUsage', { used: formatBytes(used), effective: formatBytes(effective) })}
              </span>
              {quotaKnown ? <Tag tone={usage.graceExpired ? 'danger' : usage.overLimit ? 'warning' : 'success'}>{percent}%</Tag> : null}
            </div>
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <UsageStat label={t('account.storage.used')} value={formatBytes(used)} />
              <UsageStat label={t('account.storage.purchased')} value={formatBytes(purchased)} />
              <UsageStat label={t('account.storage.remaining')} value={formatBytes(remaining)} />
              <UsageStat label={t('account.storage.nextExpiresAt')} value={expiryLabel} />
            </div>
            <p className="text-caption text-muted">
              {t('account.storage.baseReserved', {
                base: formatBytes(usage.baseBytes),
                effective: formatBytes(usage.effectiveBytes),
                reserved: formatBytes(usage.reservedBytes),
              })}
            </p>
            <p className="text-caption text-muted">
              {t('account.storage.dailyUsage', {
                used: formatBytes(usage.dailyUsedBytes),
                budget: formatBytes(usage.dailyBudgetBytes),
              })}
            </p>
            {usage.overLimit ? <Notice radius="lg" tone="warning">{t('account.storage.overLimit')}</Notice> : null}
            {usage.graceExpired ? <Notice radius="lg" tone="danger">{t('account.storage.graceExpired')}</Notice> : null}
            {usage.readOnly ? <Notice radius="lg" tone="info">{t('account.storage.readOnly')}</Notice> : null}
          </div>
        )}
      </SettingsCard>

      <SettingsCard title={t('account.storage.grantsTitle')}>
        {grants.length === 0 ? (
          <EmptyState title={t('account.storage.grantsEmpty')} description={t('account.storage.grantsEmptyHint')} />
        ) : (
          <ul className="flex flex-col gap-2">
            {grants.map((row) => (
              <li
                key={row.id}
                className="flex items-center gap-3 rounded-md border border-line-subtle bg-control-surface px-3 py-2"
              >
                <Tag tone={STATUS_TONE[row.status]}>{t(STATUS_LABEL_KEY[row.status])}</Tag>
                <span className="min-w-0 flex-1 truncate text-ui text-fg">{sourceLabel(row, t)}</span>
                <span className="shrink-0 text-caption text-muted">{validityLabel(row, t)}</span>
                <span className="shrink-0 text-caption text-muted">{formatStorageDateTime(row.startsAt)}</span>
                <span className="shrink-0 text-ui text-fg">+{formatBytes(row.bytes)}</span>
              </li>
            ))}
          </ul>
        )}
      </SettingsCard>

      <OssConfigCard ports={ports} />
    </div>
  )
}
