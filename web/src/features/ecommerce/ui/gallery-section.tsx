import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { Tag } from '@/shared/ui/tag'
import { EmptyState } from './empty-state'
import type { EcommerceOutputStatus, EcommerceRound } from '../model/types'
import type { OutputFilter } from '../model/rules'
import { outputStatusTone } from '../model/rules'

const FILTER_KEYS: Record<EcommerceOutputStatus | 'all', MessageKey> = {
  all: 'ecommerce.gallery.filter.all',
  running: 'ecommerce.gallery.filter.running',
  succeeded: 'ecommerce.gallery.filter.succeeded',
  failed: 'ecommerce.gallery.filter.failed',
  queued: 'ecommerce.gallery.filter.all',
  cancelled: 'ecommerce.gallery.filter.all',
}

/** 作品画廊：状态筛选 + 进度 / 结果网格；生成链路未接入时空态，产物操作 disabled。 */
export function GallerySection(props: {
  rounds: EcommerceRound[]
  filter: OutputFilter
  statusCounts: Record<EcommerceOutputStatus, number>
  unavailable: boolean
  onFilter: (patch: Partial<OutputFilter>) => void
  onRetry: (roundId: string) => void
  onCancel: (roundId: string) => void
  onRefresh: () => void
}) {
  const t = useT()
  const { rounds, filter, statusCounts, unavailable, onFilter, onRetry, onCancel, onRefresh } = props

  const filters: Array<{ value: OutputFilter['status']; count: number }> = [
    { value: 'all', count: statusCounts.queued + statusCounts.running + statusCounts.succeeded + statusCounts.failed + statusCounts.cancelled },
    { value: 'running', count: statusCounts.running },
    { value: 'succeeded', count: statusCounts.succeeded },
    { value: 'failed', count: statusCounts.failed },
  ]

  return (
    <div className="flex h-full min-h-0 flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Segmented
          aria-label={t('ecommerce.gallery.filter.all')}
          value={filter.status}
          onValueChange={(value) => onFilter({ status: value })}
          options={filters.map((item) => ({
            value: item.value,
            label: `${t(FILTER_KEYS[item.value]!)} · ${item.count}`,
          }))}
        />
        <Input
          className="min-w-40 flex-1"
          value={filter.keyword}
          placeholder={t('ecommerce.gallery.searchPlaceholder')}
          onChange={(event) => onFilter({ keyword: event.target.value })}
        />
        <Button variant="ghost" size="sm" onClick={onRefresh}>
          {t('ecommerce.common.refresh')}
        </Button>
      </div>

      {rounds.length === 0 ? (
        <EmptyState title={t('ecommerce.gallery.emptyTitle')} body={t('ecommerce.gallery.emptyBody')} />
      ) : (
        <div className="grid min-h-0 grid-cols-2 gap-2 overflow-y-auto sm:grid-cols-3">
          {rounds.map((round) =>
            round.outputs.map((output) => (
              <div
                key={output.id}
                className="flex flex-col gap-1.5 rounded-lg border border-line-subtle bg-surface p-3"
              >
                <div className="flex aspect-[4/3] items-center justify-center rounded-md bg-sunken text-muted">
                  {t('ecommerce.gallery.progress')}
                </div>
                <Tag tone={outputStatusTone(output.status)}>{t(FILTER_KEYS[output.status]!)}</Tag>
                <div className="flex gap-1.5">
                  <Button variant="subtle" size="sm" disabled={unavailable} onClick={() => onRetry(round.id)}>
                    {t('ecommerce.common.retry')}
                  </Button>
                  <Button variant="ghost" size="sm" disabled={unavailable} onClick={() => onCancel(round.id)}>
                    {t('ecommerce.common.cancel')}
                  </Button>
                </div>
              </div>
            )),
          )}
        </div>
      )}
    </div>
  )
}
