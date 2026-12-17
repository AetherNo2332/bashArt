import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import { formatBytes, quotaPercent } from '../model/format'
import type { QuotaStatus } from '../model/types'

/**
 * 存储用量条：role=progressbar，aria-valuemin/max/now/text 齐备。
 * 配额未知 / 超限 / 宽限期已过三种语义分别呈现；扩容入口在端口未接入时 disabled。
 */
export function StorageUsage({ quota }: { quota: QuotaStatus }) {
  const t = useT()
  const percent = quotaPercent(quota)
  const label = quota.known
    ? t('assets.storage.usage', { used: formatBytes(quota.usedBytes), granted: formatBytes(quota.grantedBytes) })
    : t('assets.storage.unknown')

  const tone = quota.graceExpired ? 'danger' : quota.overLimit ? 'warning' : 'success'
  const statusText = quota.graceExpired
    ? t('assets.storage.graceExpired')
    : quota.overLimit
      ? t('assets.storage.overLimit')
      : null

  return (
    <div className="flex items-center gap-3 rounded-md border border-line bg-surface px-3 py-2">
      <div
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent}
        aria-label={label}
        className="h-2 min-w-32 flex-1 overflow-hidden rounded-full bg-control-surface"
      >
        <div
          className={cn('h-full rounded-full', quota.overLimit ? 'bg-danger' : 'bg-accent')}
          style={{ width: `${percent}%` }}
        />
      </div>
      <span className="shrink-0 text-caption text-muted">{label}</span>
      {statusText ? <Tag tone={tone}>{statusText}</Tag> : null}
      <Button variant="ghost" size="sm" disabled={!quota.known}>
        {t('assets.storage.expand')}
      </Button>
    </div>
  )
}
