import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ComposerBlock } from './composer-block'
import { EmptyState } from './empty-state'
import type { EcommerceDirection } from '../model/types'

/** 四套视觉方向推荐：目录 / 分析任务未接入时展示空态与跳过入口。 */
export function DirectionSection(props: {
  directions: EcommerceDirection[]
  unavailable: boolean
  onSelect: (id: string) => void
  onSkip: () => void
}) {
  const t = useT()
  const { directions, unavailable, onSelect, onSkip } = props

  return (
    <ComposerBlock title={t('ecommerce.direction.label')}>
      {directions.length > 0 ? (
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          {directions.map((direction) => (
            <button
              key={direction.id}
              type="button"
              disabled={unavailable}
              onClick={() => onSelect(direction.id)}
              className="flex flex-col gap-1 rounded-lg border border-line-subtle bg-surface px-3 py-2 text-left transition-colors duration-[var(--motion-dur-fast)] hover:bg-line-subtle disabled:cursor-not-allowed disabled:text-muted disabled:bg-control-surface-disabled disabled:border-line-subtle disabled:hover:bg-control-surface-disabled disabled:hover:border-line-subtle disabled:active:bg-control-surface-disabled disabled:active:border-line-subtle"
            >
              <span className="text-ui font-semibold text-fg">{direction.title}</span>
              <span className="text-caption text-muted">{direction.summary}</span>
            </button>
          ))}
        </div>
      ) : (
        <EmptyState title={t('ecommerce.direction.emptyTitle')} body={t('ecommerce.direction.emptyBody')} />
      )}
      <Button variant="ghost" size="sm" disabled={unavailable} onClick={onSkip}>
        {t('ecommerce.direction.skip')}
      </Button>
    </ComposerBlock>
  )
}
