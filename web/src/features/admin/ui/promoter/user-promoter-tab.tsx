import { useT } from '@/i18n/react'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import type { UserPromoterState } from './use-user-promoter'

/**
 * 推广人详情区：展示端口提供的推广码、返佣比例（bps/100）、策略状态与四项统计。
 *
 * 数值原样来自 `AdminPromoterView`，不在这里重算佣金或拼接业务规则；
 * null / 失败态显示明确空态，不展示任何伪造数字。
 */
export function UserPromoterTab(props: { state: UserPromoterState }) {
  const t = useT()
  const { state } = props

  if (state.status === 'loading') {
    return <p className="text-caption text-muted">{t('admin.promoter.loading')}</p>
  }
  if (state.status === 'failed') {
    return <Notice tone="danger">{t('admin.promoter.loadFailed')}</Notice>
  }
  if (state.status === 'unavailable' || state.promoter === null) {
    return (
      <EmptyState
        variant="muted"
        title={t('admin.promoter.empty')}
        description={t('admin.promoter.unavailable')}
      />
    )
  }

  const promoter = state.promoter
  const facts: Array<[string, string]> = [
    [t('admin.promoter.code'), promoter.code],
    [t('admin.promoter.rate'), `${promoter.rateBps / 100}%`],
    [t('admin.promoter.status'), `${promoter.enabled ? t('admin.common.yes') : t('admin.common.no')} · ${promoter.mode}`],
    [t('admin.promoter.referredCount'), String(promoter.referredCount)],
    [t('admin.promoter.paidInviteeCount'), String(promoter.paidInviteeCount)],
    [t('admin.promoter.commissionCount'), String(promoter.commissionCount)],
    [t('admin.promoter.totalCommission'), String(promoter.totalCommissionMicrocredits)],
  ]

  return (
    <dl className="flex flex-col gap-2">
      {facts.map(([label, value]) => (
        <div key={label} className="flex items-start justify-between gap-4">
          <dt className="text-caption text-muted">{label}</dt>
          <dd className="text-ui text-fg">{value || '—'}</dd>
        </div>
      ))}
    </dl>
  )
}
