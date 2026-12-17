import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import { ComposerBlock } from './composer-block'
import { EmptyState } from './empty-state'
import type { EcommerceReviewItem, EcommerceReviewStatus } from '../model/types'

const STATUS_TONE: Record<EcommerceReviewStatus, 'default' | 'success' | 'danger'> = {
  pending: 'default',
  revised: 'success',
  excluded: 'danger',
}

/** 图片方案审阅：商品分析 / 事实待确认项 / 逐张编辑；方案数据未接入时空态。 */
export function ReviewSection(props: {
  items: EcommerceReviewItem[]
  unavailable: boolean
  onRevise: (id: string) => void
  onExclude: (id: string) => void
}) {
  const t = useT()
  const { items, unavailable, onRevise, onExclude } = props

  if (items.length === 0) {
    return (
      <ComposerBlock title={t('ecommerce.review.label')}>
        <EmptyState title={t('ecommerce.review.emptyTitle')} body={t('ecommerce.review.emptyBody')} />
      </ComposerBlock>
    )
  }

  return (
    <ComposerBlock title={t('ecommerce.review.label')}>
      <div className="flex flex-col gap-2">
        <div className="rounded-lg border border-line-subtle bg-surface px-3 py-2">
          <p className="text-ui font-semibold text-fg">{t('ecommerce.review.analysis')}</p>
        </div>
        <div className="flex flex-col gap-1">
          <p className="text-caption text-muted">{t('ecommerce.review.facts')}</p>
          <p className="text-caption text-faint">{t('ecommerce.review.factsPending')}</p>
        </div>
        {items.map((item) => (
          <div key={item.id} className="flex flex-col gap-1.5 rounded-lg border border-line-subtle bg-surface px-3 py-2">
            <div className="flex items-center justify-between gap-2">
              <Tag tone={STATUS_TONE[item.status]}>{item.kind}</Tag>
              <span className="text-caption text-faint">{item.modelId}</span>
            </div>
            <p className="text-ui text-fg">{item.prompt}</p>
            {item.copy ? <p className="text-caption text-muted">{item.copy}</p> : null}
            <div className="flex gap-2">
              <Button variant="subtle" size="sm" disabled={unavailable} onClick={() => onRevise(item.id)}>
                {t('ecommerce.review.revise')}
              </Button>
              <Button variant="ghost" size="sm" disabled={unavailable} onClick={() => onExclude(item.id)}>
                {t('ecommerce.review.exclude')}
              </Button>
            </div>
          </div>
        ))}
      </div>
    </ComposerBlock>
  )
}
