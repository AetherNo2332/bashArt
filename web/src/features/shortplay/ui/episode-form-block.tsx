import { Trash2 } from 'lucide-react'
import { Input } from '@/shared/ui/input'
import { Textarea } from '@/shared/ui/textarea'
import { useT } from '@/i18n/react'
import type { EpisodeDraft } from '../model/types'
import { MAX_SCRIPT_CHARS } from '../model/types'
import { scriptLength } from '../model/rules'

/** 新建页单集表单块：集标题 + 原文 + 字数计数 + 删除（仅剩一集时禁用）。 */
export interface EpisodeFormBlockProps {
  index: number
  episode: EpisodeDraft
  canRemove: boolean
  available: boolean
  onChange: (patch: Partial<Pick<EpisodeDraft, 'title' | 'scriptText'>>) => void
  onRemove: () => void
}

export function EpisodeFormBlock({
  index,
  episode,
  canRemove,
  available,
  onChange,
  onRemove,
}: EpisodeFormBlockProps) {
  const t = useT()
  const count = scriptLength(episode.scriptText)
  const overLimit = count > MAX_SCRIPT_CHARS

  return (
    <section className="flex flex-col gap-2 rounded-lg border border-line-subtle bg-surface p-4">
      <div className="flex items-center justify-between gap-2">
        <span className="text-caption font-medium text-muted">
          {t('shortplay.create.episodeIndex', { n: index + 1 })}
        </span>
        <button
          type="button"
          aria-label={t('shortplay.create.removeEpisode')}
          disabled={!canRemove || !available}
          onClick={onRemove}
          className="inline-flex h-8 w-8 items-center justify-center rounded-md text-muted transition-colors hover:bg-line-subtle hover:text-danger disabled:cursor-not-allowed disabled:bg-transparent disabled:text-muted disabled:hover:bg-transparent disabled:hover:text-muted"
        >
          <Trash2 className="size-4" aria-hidden />
        </button>
      </div>
      <Input
        value={episode.title}
        placeholder={t('shortplay.create.episodeTitlePlaceholder')}
        disabled={!available}
        onChange={(event) => onChange({ title: event.target.value })}
      />
      <Textarea
        rows={4}
        value={episode.scriptText}
        placeholder={t('shortplay.create.scriptPlaceholder')}
        disabled={!available}
        className="max-h-48"
        onChange={(event) => onChange({ scriptText: event.target.value })}
      />
      <div className="flex items-center justify-between gap-2">
        <span
          className={overLimit ? 'text-label text-danger' : 'text-label text-muted'}
        >
          {t('shortplay.create.scriptCount', { count, max: MAX_SCRIPT_CHARS })}
        </span>
        {overLimit ? (
          <span className="text-label text-danger">
            {t('shortplay.create.scriptOverLimit', { max: MAX_SCRIPT_CHARS })}
          </span>
        ) : null}
      </div>
    </section>
  )
}
