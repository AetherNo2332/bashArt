import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { Input } from '@/shared/ui/input'
import type { DramaEpisode } from '../../model/types'
import { StagePips } from './stage-pips'

interface EpisodeRailProps {
  episodes: DramaEpisode[]
  activeId: string | null
  search: string
  onSearch: (query: string) => void
  onSelect: (id: string) => void
}

/** 剧集侧栏：搜索 + 剧集列表（集号 / 标题 / 六段进度点）。 */
export function EpisodeRail({
  episodes,
  activeId,
  search,
  onSearch,
  onSelect,
}: EpisodeRailProps) {
  const t = useT()

  return (
    <aside className="flex max-h-56 shrink-0 flex-col border-b border-line bg-raised md:max-h-none md:w-drama-rail md:border-b-0 md:border-r">
      <div className="border-b border-line-subtle p-3">
        <Input
          surface="sunken"
          placeholder={t('drama.studio.episode.search')}
          aria-label={t('drama.studio.episode.search')}
          value={search}
          onChange={(event) => onSearch(event.target.value)}
        />
      </div>

      <div className="flex min-h-0 flex-1 flex-col gap-1.5 overflow-y-auto p-2">
        {episodes.length === 0 ? (
          <p className="m-1 rounded-xl border border-dashed border-line-subtle bg-sunken px-3 py-8 text-center text-caption text-muted">
            {t('drama.studio.episode.empty')}
          </p>
        ) : (
          episodes.map((episode) => {
            const active = episode.id === activeId
            const normalizedTitle = episode.title.replace(/\s+/g, '')
            const titleIsNumber =
              normalizedTitle ===
              (t('drama.studio.episode.numberLabel', { number: episode.number }) || '').replace(
                /\s+/g,
                '',
              )
            return (
              <button
                key={episode.id}
                type="button"
                aria-pressed={active}
                onClick={() => onSelect(episode.id)}
                className={cn(
                  'grid min-h-14 w-full grid-cols-[36px_minmax(0,1fr)] items-center gap-2.5 rounded-lg border p-2 text-left text-fg transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                  active
                    ? 'border-line-strong bg-surface shadow-inset'
                    : 'border-transparent hover:bg-menu-item-hover',
                )}
              >
                <span
                  className={cn(
                    'grid h-9 w-9 place-items-center rounded-md text-caption font-semibold tabular-nums',
                    active ? 'bg-control-selected-bg text-fg' : 'bg-sunken text-muted',
                  )}
                >
                  {String(episode.number).padStart(2, '0')}
                </span>
                <span className="flex min-w-0 flex-col gap-1">
                  <span className="flex items-center justify-between gap-2">
                    <span className="truncate text-body font-medium leading-5 text-fg">
                      {episode.title}
                    </span>
                    <StagePips episode={episode} />
                  </span>
                  {titleIsNumber ? null : (
                    <span className="truncate text-label text-muted">
                      {t('drama.studio.episode.numberLabel', { number: episode.number })}
                    </span>
                  )}
                </span>
              </button>
            )
          })
        )}
      </div>
    </aside>
  )
}
