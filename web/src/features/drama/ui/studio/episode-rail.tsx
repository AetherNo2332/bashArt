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

/** 剧集侧栏：搜索 + 剧集列表（集号 / 标题 / 阶段与进度）。 */
export function EpisodeRail({ episodes, activeId, search, onSearch, onSelect }: EpisodeRailProps) {
  const t = useT()

  return (
    <aside className="flex max-h-56 shrink-0 flex-col border-b border-line bg-sunken md:max-h-none md:w-drama-rail md:border-b-0 md:border-r">
      <div className="border-b border-line p-2">
        <Input
          surface="sunken"
          className="h-8 text-label"
          placeholder={t('drama.studio.episode.search')}
          aria-label={t('drama.studio.episode.search')}
          value={search}
          onChange={(event) => onSearch(event.target.value)}
        />
      </div>

      <div className="flex min-h-0 flex-1 flex-col gap-0 overflow-y-auto p-2">
        {episodes.length === 0 ? (
          <p className="m-1 rounded-xl border border-dashed border-line-subtle bg-sunken px-3 py-8 text-center text-caption text-muted">
            {t('drama.studio.episode.empty')}
          </p>
        ) : (
          episodes.map((episode) => {
            const active = episode.id === activeId
            return (
              <button
                key={episode.id}
                type="button"
                aria-pressed={active}
                onClick={() => onSelect(episode.id)}
                className={cn(
                  'grid min-h-[60px] w-full grid-cols-[38px_minmax(0,1fr)] items-center gap-2 rounded-xl border p-2 text-left text-fg transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                  active ? 'border-line-strong bg-surface shadow-xs' : 'border-transparent hover:bg-surface-hover',
                )}
              >
                <span
                  className={cn(
                    'grid size-[38px] place-items-center rounded-lg text-label font-semibold tabular-nums',
                    active ? 'bg-accent-soft text-accent' : 'bg-sunken text-muted',
                  )}
                >
                  {String(episode.number).padStart(2, '0')}
                </span>
                <span className="flex min-w-0 flex-col gap-1">
                  <span className="truncate text-body font-medium leading-5 text-fg">{episode.title}</span>
                  <span className="flex items-center justify-between gap-2 text-label text-faint">
                    <span className="truncate">{t('drama.studio.view.production')}</span>
                    <StagePips episode={episode} />
                  </span>
                </span>
              </button>
            )
          })
        )}
      </div>
    </aside>
  )
}
