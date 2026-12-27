import { ArrowUpRight, RefreshCw, Search, Sparkles, Star } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { Input } from '@/shared/ui/input'
import type { InspirationsApi } from '../../hooks/use-inspirations'
import {
  safeExternalUrl,
  type InspirationCategoryFilter,
  type InspirationItem,
} from '../../model/inspirations'
import { INSPIRATION_CATEGORY_META as CATEGORY_META, INSPIRATION_CATEGORY_ORDER } from './inspiration-category-meta'
import { InspirationDetailDialog } from './inspiration-detail-dialog'

const SKELETON_ITEMS = [0, 1, 2, 3, 4, 5, 6, 7] as const

const CATEGORY_OPTIONS: readonly { value: InspirationCategoryFilter; labelKey: string }[] = [
  { value: 'all', labelKey: 'creation.gallery.category.all' },
  ...INSPIRATION_CATEGORY_ORDER.map((category) => ({
    value: category,
    labelKey: CATEGORY_META[category].labelKey,
  })),
  { value: 'favorites', labelKey: 'creation.inspiration.favoritesTab' },
]

const CARD_GRID = 'grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4'

function InspirationCard({
  item,
  favorited,
  onSelect,
  onToggleFavorite,
  onUsePrompt,
}: {
  item: InspirationItem
  favorited: boolean
  onSelect: (item: InspirationItem) => void
  onToggleFavorite: (id: string) => void
  onUsePrompt: (prompt: string) => void
}) {
  const t = useT()
  const [imgFailed, setImgFailed] = useState(false)
  const meta = CATEGORY_META[item.category]
  const Icon = meta.Icon
  const showCover = Boolean(item.coverUrl && !imgFailed)

  return (
    <article
      data-inspiration-card={item.id}
      className="group relative flex flex-col overflow-hidden rounded-xl border border-line bg-surface transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:border-line-strong hover:bg-raised"
    >
      <button
        type="button"
        onClick={() => onSelect(item)}
        className="flex h-full w-full flex-col text-left focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-[var(--bc-focus)]"
      >
        <div
          className="relative aspect-[16/10] w-full overflow-hidden border-b border-line-subtle bg-sunken"
          style={
            showCover
              ? undefined
              : {
                  backgroundImage: `radial-gradient(85% 95% at 20% 10%, color-mix(in oklch, ${meta.glow} 22%, transparent), transparent 72%)`,
                }
          }
        >
          {showCover ? (
            <img
              src={item.coverUrl}
              alt={item.title}
              referrerPolicy="no-referrer"
              loading="lazy"
              decoding="async"
              onError={() => setImgFailed(true)}
              className="h-full w-full object-cover transition-transform duration-[var(--motion-dur-slow)] ease-out-soft group-hover:scale-[1.03]"
            />
          ) : (
            <div className="flex h-full w-full flex-col justify-between p-4">
              <div className="flex justify-end">
                <Icon className="size-6 text-faint" aria-hidden="true" />
              </div>
              <p className="line-clamp-3 font-mono text-label leading-relaxed text-muted">
                {imgFailed ? t('creation.inspiration.coverError') : item.prompt}
              </p>
            </div>
          )}

          <span className="absolute left-2.5 top-2.5 inline-flex items-center gap-1 rounded-full border border-line-subtle bg-glass px-2 py-0.5 text-label font-medium text-fg backdrop-blur-sm">
            <Icon className="size-3" aria-hidden="true" />
            {t(meta.labelKey as Parameters<typeof t>[0])}
          </span>
        </div>

        <div className="flex min-w-0 flex-1 flex-col gap-1.5 px-3.5 py-3">
          <h3 title={item.title} className="truncate text-ui font-medium text-fg">
            {item.title}
          </h3>
          <p className="line-clamp-2 flex-1 text-caption leading-[var(--lh-body)] text-muted">
            {item.summary}
          </p>
          <div className="mt-1 flex items-center justify-between gap-2 pt-1 text-label text-faint">
            <span className="truncate">{item.author}</span>
            {item.tags.length > 0 ? (
              <span className="shrink-0 truncate rounded-sm border border-line-subtle bg-app px-1.5 py-0.5">
                {item.tags[0]}
              </span>
            ) : null}
          </div>
        </div>
      </button>

      <div
        className={cn(
          'absolute right-2.5 top-2.5 flex items-center gap-1.5 transition-opacity duration-[var(--motion-dur-fast)]',
          favorited ? 'opacity-100' : 'opacity-0 group-hover:opacity-100 group-focus-within:opacity-100',
        )}
      >
        <button
          type="button"
          aria-label={favorited ? t('creation.gallery.unfavorite') : t('creation.gallery.favorite')}
          aria-pressed={favorited}
          onClick={() => onToggleFavorite(item.id)}
          className="inline-flex size-7 items-center justify-center rounded-full border border-line-subtle bg-glass text-fg backdrop-blur-sm transition-colors hover:bg-raised"
        >
          <Star className={cn('size-3.5', favorited && 'fill-current')} aria-hidden="true" />
        </button>
        <button
          type="button"
          aria-label={t('creation.inspiration.usePrompt')}
          title={t('creation.inspiration.usePrompt')}
          onClick={() => onUsePrompt(item.prompt)}
          className="inline-flex size-7 items-center justify-center rounded-full border border-line-subtle bg-glass text-fg backdrop-blur-sm transition-colors hover:bg-accent hover:text-accent-fg"
        >
          <ArrowUpRight className="size-3.5" aria-hidden="true" />
        </button>
      </div>
    </article>
  )
}

/**
 * 首页纯前端灵感大厅：按需读取公开提示词和远程封面，
 * 支持四类 + 收藏筛选、关键词检索、详情预览与一键填入顶部主输入框。
 */
export function InspirationGallery({
  api,
  onUsePrompt,
}: {
  api: InspirationsApi
  onUsePrompt: (prompt: string) => void
}) {
  const t = useT()
  const [selected, setSelected] = useState<InspirationItem | null>(null)

  const [limit, setLimit] = useState(24)
  const sourceMap = useMemo(
    () => new Map(api.catalog.sources.map((source) => [source.id, source])),
    [api.catalog.sources],
  )

  return (
    <div data-inspiration-gallery className="flex flex-col gap-5">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex flex-wrap items-center gap-1.5" role="tablist" aria-label={t('creation.inspiration.title')}>
          {CATEGORY_OPTIONS.map((option) => {
            const active = api.category === option.value
            const isFav = option.value === 'favorites'
            return (
              <button
                key={option.value}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => { setLimit(24); api.setCategory(option.value) }}
                className={cn(
                  'inline-flex h-8 items-center gap-1.5 rounded-full border px-3 text-caption transition-colors duration-[var(--motion-dur-fast)]',
                  active
                    ? 'border-line-strong bg-control-selected-bg font-medium text-fg'
                    : 'border-transparent text-muted hover:bg-line-subtle hover:text-fg',
                )}
              >
                {isFav ? <Star className={cn('size-3', active && 'fill-current')} aria-hidden="true" /> : null}
                <span>{t(option.labelKey as Parameters<typeof t>[0])}</span>
                {isFav && api.favoriteCount > 0 ? (
                  <span className="text-label text-faint">{api.favoriteCount}</span>
                ) : null}
              </button>
            )
          })}
        </div>

        <div className="flex items-center gap-2">
          {api.loaded ? (
            <Button type="button" variant="outline" size="sm" onClick={() => { setLimit(24); api.reload() }}>
              <RefreshCw className="size-3.5" aria-hidden="true" />
              {t('creation.inspiration.refresh')}
            </Button>
          ) : null}
          <div className="relative w-full sm:w-60">
            <Search
              aria-hidden="true"
              className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-faint"
            />
            <Input
              value={api.keyword}
              onChange={(event) => { setLimit(24); api.setKeyword(event.target.value) }}
              placeholder={t('creation.gallery.searchPlaceholder')}
              aria-label={t('creation.gallery.searchPlaceholder')}
              className="h-8 rounded-full bg-surface pl-8 text-caption hover:bg-surface-hover focus:bg-raised"
            />
          </div>
        </div>
      </div>

      {api.loading && !api.loaded ? (
        <div role="status" aria-busy="true" data-inspiration-loading className={CARD_GRID}>
          <span className="sr-only">{t('creation.inspiration.loading')}</span>
          {SKELETON_ITEMS.map((index) => (
            <div
              key={index}
              aria-hidden="true"
              className="flex flex-col overflow-hidden rounded-xl border border-line bg-surface"
            >
              <div className="aspect-[16/10] animate-pulse bg-sunken motion-reduce:animate-none" />
              <div className="flex flex-col gap-2 p-3.5">
                <div className="h-4 w-3/4 animate-pulse rounded bg-sunken motion-reduce:animate-none" />
                <div className="h-3 w-full animate-pulse rounded bg-sunken motion-reduce:animate-none" />
                <div className="h-3 w-1/2 animate-pulse rounded bg-sunken motion-reduce:animate-none" />
              </div>
            </div>
          ))}
        </div>
      ) : api.error ? (
        <div role="alert" data-inspiration-error className="flex flex-col items-center gap-2 py-12 text-center">
          <Sparkles aria-hidden="true" className="size-8 text-faint" />
          <p className="text-ui font-medium text-fg">{t('creation.inspiration.errorTitle')}</p>
          <p className="max-w-full break-all text-caption text-muted">{api.error}</p>
          <p className="max-w-md text-caption text-muted">{t('creation.inspiration.errorHint')}</p>
          <Button type="button" variant="outline" size="sm" onClick={api.reload}>
            <RefreshCw className="size-3.5" aria-hidden="true" />
            {t('creation.recentCanvases.retry')}
          </Button>
        </div>
      ) : api.items.length === 0 ? (
        <div data-inspiration-empty className="flex flex-col items-center gap-2 py-12 text-center">
          <Sparkles aria-hidden="true" className="size-8 text-faint" />
          <p className="text-ui font-medium text-fg">
            {api.category === 'favorites'
              ? t('creation.inspiration.favoritesEmpty')
              : t('creation.gallery.empty')}
          </p>
          <p className="max-w-md text-caption text-muted">
            {api.category === 'favorites'
              ? t('creation.inspiration.favoritesEmptyHint')
              : t('creation.inspiration.emptyFilteredHint')}
          </p>
          {(api.category !== 'all' || api.keyword.trim() !== '') ? (
            <Button type="button" variant="outline" size="sm" onClick={api.resetFilters}>
              {t('creation.inspiration.clearFilters')}
            </Button>
          ) : null}
        </div>
      ) : (
        <div key={api.category} className={cn('bc-pane-enter', CARD_GRID)}>
          {api.items.slice(0, limit).map((item) => (
            <InspirationCard
              key={item.id}
              item={item}
              favorited={api.favoriteIds.has(item.id)}
              onSelect={setSelected}
              onToggleFavorite={api.toggleFavorite}
              onUsePrompt={onUsePrompt}
            />
          ))}
        </div>
      )}

      {api.items.length > limit ? (
        <Button type="button" variant="outline" className="self-center" onClick={() => setLimit(limit + 24)}>
          {t('creation.inspiration.more')}
        </Button>
      ) : null}

      {api.catalog.sources.length > 0 ? (
        <p className="pt-2 text-center text-label text-faint">
          {t('creation.inspiration.attributionPrefix')}{' '}
          {api.catalog.sources.map((source, index) => {
            const href = safeExternalUrl(source.repository)
            return (
              <span key={source.id}>
                {index > 0 ? ' · ' : null}
                {href ? (
                  <a
                    href={href}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="underline underline-offset-2 transition-colors hover:text-muted"
                  >
                    {source.name}
                  </a>
                ) : (
                  source.name
                )}{' '}
                ({source.license})
              </span>
            )
          })}
        </p>
      ) : null}

      <InspirationDetailDialog
        item={selected}
        source={selected ? sourceMap.get(selected.sourceId) : undefined}
        favorited={selected ? api.favoriteIds.has(selected.id) : false}
        onClose={() => setSelected(null)}
        onToggleFavorite={api.toggleFavorite}
        onCopyPrompt={api.copyPrompt}
        onUsePrompt={onUsePrompt}
      />
    </div>
  )
}
