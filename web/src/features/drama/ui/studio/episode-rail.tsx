import { Plus, ListPlus, Trash2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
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
  onAdd: () => void
  onInsert: () => void
  onDelete: (id: string) => void
  unavailable: boolean
}

/** 剧集侧栏：搜索 + 剧集列表（集号 / 标题 / 四段进度点）+ 增删插操作。 */
export function EpisodeRail({
  episodes,
  activeId,
  search,
  onSearch,
  onSelect,
  onAdd,
  onInsert,
  onDelete,
  unavailable,
}: EpisodeRailProps) {
  const t = useT()

  return (
    <aside className="flex w-64 shrink-0 flex-col gap-3 border-r border-line bg-surface p-3">
      <Input
        placeholder={t('drama.studio.episode.search')}
        aria-label={t('drama.studio.episode.search')}
        value={search}
        onChange={(event) => onSearch(event.target.value)}
      />

      <div className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto">
        {episodes.length === 0 ? (
          <p className="px-2 py-4 text-caption text-muted">{t('drama.studio.episode.empty')}</p>
        ) : (
          episodes.map((episode) => (
            <button
              key={episode.id}
              type="button"
              aria-pressed={episode.id === activeId}
              onClick={() => onSelect(episode.id)}
              className={cn(
                'flex flex-col gap-1.5 rounded-md border border-transparent px-3 py-2 text-left transition-colors',
                'hover:bg-line-subtle disabled:cursor-not-allowed disabled:bg-transparent disabled:text-muted disabled:hover:bg-transparent disabled:hover:text-muted',
                episode.id === activeId && 'bg-control-selected-bg',
              )}
            >
              <span className="flex items-center justify-between gap-2">
                <span className="truncate text-body font-medium text-fg">{episode.title}</span>
                <StagePips episode={episode} />
              </span>
              <span className="text-label text-muted">
                {t('drama.studio.episode.numberLabel', { number: episode.number })}
              </span>
            </button>
          ))
        )}
      </div>

      <div className="flex items-center gap-2">
        <Button variant="outline" size="sm" disabled={unavailable} onClick={onAdd}>
          <Plus />
          {t('drama.studio.episode.add')}
        </Button>
        <Button variant="ghost" size="sm" disabled={unavailable} onClick={onInsert}>
          <ListPlus />
          {t('drama.studio.episode.insert')}
        </Button>
        <Button
          variant="ghost"
          size="sm"
          disabled={unavailable || activeId === null}
          onClick={() => activeId && onDelete(activeId)}
        >
          <Trash2 />
          {t('drama.studio.episode.delete')}
        </Button>
      </div>
    </aside>
  )
}
