import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { modelIconComponent } from '../../model/icon-registry'
import {
  formatMicrocredits,
  formatRate,
  healthTone,
  tierSpecLabel,
} from '../../model/channel-workspace'
import { capabilityKey } from '../../model/channel-workspace-labels'
import type {
  AdminChannelModelHealth,
  AdminChannelModelRecord,
  AdminPriceTierRecord,
} from '../../model/types'

/** 能力标签：未知值原样展示，不猜测译名。 */
export function CapabilityTag(props: { capability: string }) {
  const t = useT()
  const key = capabilityKey(props.capability)
  return <Tag tone="default">{key ? t(key) : props.capability || t('admin.channelWorkspace.unconfigured')}</Tag>
}

/** 模型图标占位：只解析受限注册表内的 lucide 图标；白名单外回退首字母，不引入第三方品牌图标库。 */
export function ModelIconBox(props: { token: string; label: string }) {
  const Icon = modelIconComponent(props.token)
  const initial = props.label.slice(0, 1).toUpperCase() || '?'
  return (
    <span
      aria-hidden="true"
      className="flex size-8 shrink-0 items-center justify-center rounded-md border border-line bg-raised text-caption font-semibold text-fg"
    >
      {Icon ? <Icon className="size-4" /> : initial}
    </span>
  )
}

/** 健康成功率色阶 → Tag tone（纯展示映射）。 */
export function healthTagTone(rate: number | null | undefined, samples: number): TagTone {
  const tone = healthTone(rate, samples)
  return tone === 'neutral' ? 'default' : tone
}

/** 24h 健康单元格：成功率 + 最近 10 次结果小块 + 悬停详情，全部来自读时聚合。 */
export function HealthCell(props: {
  health?: AdminChannelModelHealth
  loading?: boolean
  unavailable?: boolean
}) {
  const t = useT()
  const health = props.health
  if (props.unavailable) {
    return <span className="text-caption text-muted">{t('admin.channelWorkspace.health.unavailable')}</span>
  }
  if (props.loading && !health) {
    return <span className="text-caption text-muted">{t('admin.channelWorkspace.loading')}</span>
  }
  if (!health || health.requests7d <= 0) {
    return <span className="text-caption text-muted">{t('admin.channelWorkspace.health.noCalls')}</span>
  }
  const rate = health.successRate24h
  const tone = healthTagTone(rate, health.requests24h)
  const slots = Array.from({ length: 10 }, (_, index) => {
    const offset = 10 - health.recentResults.length
    return index < offset ? null : health.recentResults[index - offset]
  })
  const tx = t
  const detailParts: string[] = []
  const line24 = tx('admin.channelWorkspace.health.detail24h', {
    requests: String(health.requests24h),
    succeeded: String(health.succeeded24h),
    failed: String(health.failed24h),
  })
  const line7d = tx('admin.channelWorkspace.health.detail7d', {
    rate: formatRate(health.successRate7d),
    requests: String(health.requests7d),
  })
  const lineP95 = tx('admin.channelWorkspace.health.detailP95', {
    p95: health.p95LatencyMs24h ? `${health.p95LatencyMs24h}ms` : '--',
  })
  detailParts.push(line24, line7d, lineP95)
  if (health.lastFailedAt) {
    const lineFailure = tx('admin.channelWorkspace.health.detailLastFailure', {
      at: health.lastFailedAt,
      code: health.lastErrorCode,
    })
    detailParts.push(lineFailure)
  }
  const detail = detailParts.filter(Boolean).join('\n')

  return (
    <div title={detail} className="flex min-w-28 flex-col gap-1" tabIndex={0}>
      <div className="flex items-center gap-1.5">
        <Tag tone={tone}>{health.requests24h ? formatRate(rate) : t('admin.channelWorkspace.health.noCalls24h')}</Tag>
        <span className="text-caption text-muted tabular-nums">
          {health.requests24h ? `${health.requests24h}` : formatRate(health.successRate7d)}
        </span>
      </div>
      <div className="flex items-center gap-0.5" aria-hidden="true">
        {slots.map((ok, index) => (
          <span
            key={index}
            className={cn(
              'inline-block size-1.5 rounded-full',
              ok === true ? 'bg-success' : ok === false ? 'bg-danger' : 'bg-line',
            )}
          />
        ))}
      </div>
    </div>
  )
}

/** 规格成本价 / 销售价摘要：成本列由后端提供才显示，绝不推算。 */
export function CostSummaryCell(props: {
  item: AdminChannelModelRecord
  /** undefined = 尚未读取；null = 读取失败不可用；数组 = 服务端真实价格档。 */
  tiers?: AdminPriceTierRecord[] | null
  loading?: boolean
}) {
  const t = useT()
  if (props.tiers === null) {
    return <span className="text-caption text-muted">{t('admin.channelWorkspace.cost.unavailable')}</span>
  }
  if (props.loading || props.tiers === undefined) {
    return <span className="text-caption text-muted">{t('admin.channelWorkspace.loading')}</span>
  }
  const tiers = props.tiers.filter((tier) => tier.enabled)
  if (tiers.length === 0) {
    return <Tag tone="warning">{t('admin.channelWorkspace.cost.noEnabledTier')}</Tag>
  }
  const renderTier = (tier: AdminPriceTierRecord) => {
    const spec = tierSpecLabel(tier) || t('admin.channelWorkspace.cost.defaultSpec')
    const sale = tier.priceConfigured
      ? formatMicrocredits(
          tier.unitPriceMicrocredits ||
            tier.inputTokenPriceMicrocredits ||
            tier.outputTokenPriceMicrocredits,
        )
      : t('admin.channelWorkspace.cost.unset')
    return (
      <div key={tier.id} className="flex flex-col text-caption">
        <span className="font-medium text-fg">{spec}</span>
        <span className="text-muted">
          {t('admin.channelWorkspace.cost.summary', {
            cost: t('admin.channelWorkspace.cost.unset'),
            sale,
          })}
        </span>
      </div>
    )
  }
  return (
    <div className="flex min-w-56 flex-col gap-1">
      {tiers.slice(0, 3).map(renderTier)}
      {tiers.length > 3 ? (
        <details className="text-caption text-muted">
          <summary>{t('admin.channelWorkspace.cost.moreTiers', { count: String(tiers.length - 3) })}</summary>
          {tiers.slice(3).map(renderTier)}
        </details>
      ) : null}
    </div>
  )
}
