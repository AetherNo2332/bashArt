import { useT } from '@/i18n/react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Select } from '@/shared/ui/select'

const PAGE_SIZES = ['20', '50', '100'] as const

/** 分页条：页码与每页条数由父组件持有；切换每页条数回到第一页。 */
export function WorkspacePagination(props: {
  page: number
  pageSize: number
  total: number
  onPageChange: (page: number) => void
  onPageSizeChange: (pageSize: number) => void
}) {
  const t = useT()
  const pages = Math.max(1, Math.ceil(props.total / props.pageSize))
  const current = Math.min(props.page, pages)
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line px-3 py-2 text-caption text-muted">
      <span className="tabular-nums">
        {t('admin.channelWorkspace.pageOf', { page: String(current), total: String(pages) })}
      </span>
      <div className="flex items-center gap-2">
        <Select
          className="w-28"
          aria-label={t('admin.channelWorkspace.pageSize')}
          value={String(props.pageSize)}
          options={PAGE_SIZES.map((size) => ({ value: size, label: size }))}
          onValueChange={(value) => props.onPageSizeChange(Number(value))}
        />
        <Button
          variant="ghost"
          size="icon-sm"
          disabled={current <= 1}
          aria-label={t('admin.channelWorkspace.pagePrev')}
          onClick={() => props.onPageChange(current - 1)}
        >
          <ChevronLeft className="size-4" />
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          disabled={current >= pages}
          aria-label={t('admin.channelWorkspace.pageNext')}
          onClick={() => props.onPageChange(current + 1)}
        >
          <ChevronRight className="size-4" />
        </Button>
      </div>
    </div>
  )
}
