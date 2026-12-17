import {
  Download,
  MoreHorizontal,
  RefreshCw,
  RotateCcw,
  XCircle,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import {
  Dropdown,
  DropdownItem,
  DropdownSeparator,
} from '@/shared/ui/dropdown'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { Tag } from '@/shared/ui/tag'
import type { BatchFilter } from '../model/rules'
import { batchStatusTone } from '../model/rules'
import type { WorkbenchBatchItem, WorkbenchBatchStatus, WorkbenchOutput } from '../model/types'

type FilterStatus = WorkbenchBatchStatus | 'all'

interface WorkbenchGalleryProps {
  batches: WorkbenchBatchItem[]
  filter: BatchFilter
  onFilter: (patch: Partial<BatchFilter>) => void
  onRefresh: () => void
  onOpenOutput: (output: WorkbenchOutput) => void
  onRetry: (batchId: string) => void
  onCancel: (batchId: string) => void
  unavailable: boolean
}

/** 批次画廊：状态筛选 + 搜索 + 刷新 + 批次卡片与产物瓦片；空态与缺口文案就位。 */
export function WorkbenchGallery({
  batches,
  filter,
  onFilter,
  onRefresh,
  onOpenOutput,
  onRetry,
  onCancel,
  unavailable,
}: WorkbenchGalleryProps) {
  const t = useT()

  const statusOptions: { value: FilterStatus; label: string }[] = [
    { value: 'all', label: t('workbench.gallery.filter.all') },
    { value: 'running', label: t('workbench.gallery.filter.running') },
    { value: 'succeeded', label: t('workbench.gallery.filter.succeeded') },
    { value: 'failed', label: t('workbench.gallery.filter.failed') },
  ]

  return (
    <section className="flex h-full flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Segmented
          aria-label={t('workbench.gallery.filter.all')}
          options={statusOptions}
          value={filter.status}
          onValueChange={(value) => onFilter({ status: value as FilterStatus })}
        />
        <Input
          className="min-w-40 flex-1"
          value={filter.keyword}
          onChange={(event) => onFilter({ keyword: event.target.value })}
          placeholder={t('workbench.gallery.searchPlaceholder')}
          aria-label={t('workbench.gallery.searchPlaceholder')}
        />
        <Button variant="outline" size="sm" onClick={onRefresh} disabled={unavailable}>
          <RefreshCw />
          {t('workbench.common.refresh')}
        </Button>
      </div>

      {batches.length === 0 ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 py-10 text-center">
          <span className="text-heading text-fg">{t('workbench.gallery.emptyTitle')}</span>
          <span className="text-body text-muted">{t('workbench.gallery.emptyBody')}</span>
        </div>
      ) : (
        <div className="flex flex-col gap-3 overflow-y-auto">
          {batches.map((batch) => (
            <BatchCard
              key={batch.id}
              batch={batch}
              unavailable={unavailable}
              onOpenOutput={onOpenOutput}
              onRetry={onRetry}
              onCancel={onCancel}
            />
          ))}
          <span className="pt-1 text-caption text-faint">
            {t('workbench.gallery.moreRecordsHint')}
          </span>
        </div>
      )}
    </section>
  )
}

interface BatchCardProps {
  batch: WorkbenchBatchItem
  unavailable: boolean
  onOpenOutput: (output: WorkbenchOutput) => void
  onRetry: (batchId: string) => void
  onCancel: (batchId: string) => void
}

function BatchCard({ batch, unavailable, onOpenOutput, onRetry, onCancel }: BatchCardProps) {
  const t = useT()
  const tone = batchStatusTone(batch.status)

  return (
    <article className="flex flex-col gap-2 rounded-lg border border-line-subtle bg-surface p-3">
      <div className="flex items-center gap-2">
        <Tag tone={tone}>{batch.status}</Tag>
        <span className="min-w-0 flex-1 truncate text-ui text-muted">{batch.prompt}</span>
        <Dropdown
          trigger={
            <Button variant="ghost" size="icon-sm" aria-label={t('workbench.gallery.action.more')}>
              <MoreHorizontal />
            </Button>
          }
          align="end"
        >
          <DropdownItem disabled={unavailable}>{t('workbench.gallery.action.reuseParams')}</DropdownItem>
          <DropdownItem disabled={unavailable}>{t('workbench.gallery.action.copyPrompt')}</DropdownItem>
          <DropdownItem disabled={unavailable}>{t('workbench.gallery.action.downloadAll')}</DropdownItem>
          <DropdownSeparator />
          {batch.status === 'failed' ? (
            <DropdownItem disabled={unavailable} onSelect={() => onRetry(batch.id)}>
              <RotateCcw />
              {t('workbench.common.retry')}
            </DropdownItem>
          ) : null}
          {batch.status === 'running' || batch.status === 'queued' ? (
            <DropdownItem destructive disabled={unavailable} onSelect={() => onCancel(batch.id)}>
              <XCircle />
              {t('workbench.common.cancel')}
            </DropdownItem>
          ) : null}
        </Dropdown>
      </div>

      {batch.outputs.length === 0 ? (
        <div className="flex h-24 items-center justify-center rounded-md bg-sunken text-caption text-faint">
          {batch.status}
        </div>
      ) : (
        <div className="grid grid-cols-3 gap-2">
          {batch.outputs.map((output) => (
            <button
              key={output.id}
              type="button"
              onClick={() => onOpenOutput(output)}
              className="flex aspect-square items-center justify-center rounded-md bg-sunken text-caption text-faint transition-colors hover:bg-line-subtle"
            >
              <Download />
            </button>
          ))}
        </div>
      )}
    </article>
  )
}
