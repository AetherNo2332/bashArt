import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import { Tooltip } from '@/shared/ui/tooltip'
import { useT } from '@/i18n/react'
import type { EpisodeSummary } from '../model/types'
import { EmptyState } from './empty-state'

/** 分集标签：集号 / 标题 / 字数 / 资产数 / 原文预览；进精修画布入口（B-01 / B-08 占位）。 */
export interface EpisodesTabProps {
  episodes: EpisodeSummary[]
  available: boolean
  onOpenEpisode: (episodeId: string) => void
}

export function EpisodesTab({ episodes, available, onOpenEpisode }: EpisodesTabProps) {
  const t = useT()

  if (episodes.length === 0) {
    return (
      <EmptyState
        title={t('shortplay.detail.episodeEmptyTitle')}
        hint={t('shortplay.detail.noScript')}
      />
    )
  }

  return (
    <div className="flex flex-col gap-3">
      {episodes.map((episode) => (
        <article
          key={episode.id}
          className="flex flex-col gap-2 rounded-lg border border-line-subtle bg-surface p-4"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-ui font-medium text-fg">
              {t('shortplay.detail.episodeIndex', { n: episode.number })}
              {episode.title.trim() !== '' ? (
                <span className="text-muted"> · {episode.title}</span>
              ) : null}
            </span>
            <div className="flex items-center gap-2">
              <Tag>{t('shortplay.detail.episodeWordCount', { count: episode.wordCount })}</Tag>
              <Tag>
                {t('shortplay.detail.episodeAssetCount', { count: episode.assetIds.length })}
              </Tag>
            </div>
          </div>
          {episode.scriptText.trim() !== '' ? (
            <div className="max-h-40 overflow-y-auto whitespace-pre-wrap rounded-md bg-sunken p-3 text-caption leading-[var(--lh-body)] text-muted">
              {episode.scriptText}
            </div>
          ) : (
            <p className="text-body text-faint">{t('shortplay.detail.noScript')}</p>
          )}
          <div className="flex justify-end">
            <Tooltip label={t('shortplay.detail.openCanvasGap')}>
              <Button
                variant="default"
                size="sm"
                disabled={!available}
                onClick={() => onOpenEpisode(episode.id)}
              >
                {t('shortplay.detail.openCanvas')}
              </Button>
            </Tooltip>
          </div>
        </article>
      ))}
    </div>
  )
}
