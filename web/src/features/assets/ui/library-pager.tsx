import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'

export interface LibraryPagerProps {
  page: number
  pageSize: number
  total: number
  loading: boolean
  onPage: (page: number) => void
}

/** 资源列表分页条：页数 / 总数来自后端分页响应；翻页经筛选状态触发真实重拉。 */
export function LibraryPager(props: LibraryPagerProps) {
  const t = useT()
  const { page, pageSize, total, loading, onPage } = props
  if (total <= 0) return null
  const pages = Math.max(1, Math.ceil(total / Math.max(1, pageSize)))
  const canPrev = !loading && page > 1
  const canNext = !loading && page < pages

  return (
    <nav className="flex shrink-0 items-center justify-end gap-2" aria-label={t('assets.pager.summary', { page, pages, total })}>
      <span className="text-caption text-muted">
        {t('assets.pager.summary', { page, pages, total })}
      </span>
      <Button
        variant="outline"
        size="sm"
        disabled={!canPrev}
        onClick={() => onPage(page - 1)}
        aria-label={t('assets.pager.prev')}
      >
        <ChevronLeft />
        {t('assets.pager.prev')}
      </Button>
      <Button
        variant="outline"
        size="sm"
        disabled={!canNext}
        onClick={() => onPage(page + 1)}
        aria-label={t('assets.pager.next')}
      >
        {t('assets.pager.next')}
        <ChevronRight />
      </Button>
    </nav>
  )
}
