import { Inbox } from 'lucide-react'
import { useT } from '@/i18n/react'

export interface EmptyStateProps {
  /** true = 有筛选 / 搜索条件但无命中；false = 整体空态。 */
  filtered: boolean
}

/** 任务空态：整体无任务，或筛选无命中。 */
export function EmptyState({ filtered }: EmptyStateProps) {
  const t = useT()
  return (
    <div className="flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-line-strong bg-sunken p-8 text-center">
      <Inbox className="size-8 text-faint" aria-hidden />
      <p className="text-heading font-medium text-fg">
        {filtered ? t('tasks.empty.filteredTitle') : t('tasks.empty.title')}
      </p>
      <p className="text-body text-muted">
        {filtered ? t('tasks.empty.filteredDescription') : t('tasks.empty.description')}
      </p>
    </div>
  )
}
