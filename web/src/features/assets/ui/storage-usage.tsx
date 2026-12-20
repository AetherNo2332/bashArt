import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import { formatBytes, quotaPercent } from '../model/format'
import type { QuotaStatus } from '../model/types'

/**
 * 存储用量条：role=progressbar，aria-valuemin/max/now/text 齐备。
 * 配额未知 / 超限 / 宽限期已过三种语义分别呈现；扩容需要购买或管理员授予，后端无自助
 * 扩容动作、装配层也未注入购买 URL，因此入口始终 disabled 并带缺口说明，不做假响应。
 * 配额未知且仍在读取 / 统计中时不渲染 0% 进度条（避免 aria-valuenow=0 误导），
 * 改为统计中文案；非加载态的未知配额维持 unknown 呈现。
 */
export function StorageUsage({ quota, loading = false }: { quota: QuotaStatus; loading?: boolean }) {
  const t = useT()
  const counting = !quota.known && loading
  const percent = quotaPercent(quota)
  const label = counting
    ? t('assets.storage.counting')
    : quota.known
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
      {counting ? (
        <span role="status" className="min-w-32 flex-1 text-caption text-muted">
          {label}
        </span>
      ) : (
        <div
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={percent}
          aria-label={label}
          className="h-1 min-w-32 flex-1 overflow-hidden rounded-full bg-control-surface"
        >
          <div
            className={cn('h-full rounded-full', quota.overLimit ? 'bg-danger' : 'bg-accent')}
            style={{ width: `${percent}%` }}
          />
        </div>
      )}
      <span className="shrink-0 text-caption text-muted">{label}</span>
      {statusText ? <Tag tone={tone}>{statusText}</Tag> : null}
      <Button variant="ghost" size="sm" disabled title={t('assets.storage.expandGap')}>
        {t('assets.storage.expand')}
      </Button>
    </div>
  )
}
